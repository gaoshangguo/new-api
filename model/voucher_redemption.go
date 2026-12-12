package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// voucherReserveExpiryGraceSeconds bounds how long a reserve without a
// settle/refund is considered orphaned. Requests normally settle within the
// upstream timeout window; anything older is a crashed or abandoned request.
const voucherReserveExpiryGraceSeconds int64 = 2 * 60 * 60

// VoucherAllocation is one voucher batch's share of a request.
type VoucherAllocation struct {
	UserVoucherId int
	Quota         int
}

// ReserveVoucher atomically holds vouchers for a request, spending the batches
// that expire first. The enterprise pool is shared across its projects, so a
// conditional update (remaining_quota >= take) is mandatory: without it two
// concurrent projects could each pass a read check and overspend the pool.
//
// A retry of the same request must not spend again, so the live hold is returned
// as-is. "Live" is the net of reserve minus refund/compensation: a request whose
// hold was released and then retried must hold again instead of reporting a
// phantom reservation, which would make the caller under-charge cash.
func ReserveVoucher(userId, companyId int, requestId string, need int) (int, []VoucherAllocation, error) {
	if userId <= 0 || companyId <= 0 || strings.TrimSpace(requestId) == "" || need <= 0 {
		return 0, nil, nil
	}
	if need > common.MaxQuota {
		return 0, nil, fmt.Errorf("voucher reserve request is out of range: %d", need)
	}
	reserved := 0
	var allocations []VoucherAllocation
	err := DB.Transaction(func(tx *gorm.DB) error {
		held, err := voucherHoldInTx(tx, requestId)
		if err != nil {
			return err
		}
		if total := totalVoucherHold(held); total > 0 {
			reserved, allocations = total, voucherAllocations(held)
			return nil
		}
		reserved, allocations, err = reserveVoucherInTx(tx, userId, companyId, requestId, need)
		return err
	})
	if err != nil {
		return 0, nil, err
	}
	return reserved, allocations, nil
}

// SettleVoucher reconciles the held vouchers against the final charge. A charge
// larger than the live hold spends more, and a smaller charge returns the excess
// in reverse reservation order so the batches that expire first stay consumed.
//
// Settlement is idempotent per request: a replay returns the recorded share
// instead of adjusting the pool a second time.
func SettleVoucher(userId, companyId int, requestId string, actualQuota int) (int, error) {
	if userId <= 0 || strings.TrimSpace(requestId) == "" {
		return 0, nil
	}
	if actualQuota < 0 {
		return 0, fmt.Errorf("voucher settle quota cannot be negative: %d", actualQuota)
	}
	if actualQuota > common.MaxQuota {
		return 0, fmt.Errorf("voucher settle quota is out of range: %d", actualQuota)
	}
	share := 0
	err := DB.Transaction(func(tx *gorm.DB) error {
		settled, alreadySettled, err := voucherSettleRecordInTx(tx, requestId)
		if err != nil {
			return err
		}
		if alreadySettled {
			share = settled
			return nil
		}
		held, err := voucherHoldInTx(tx, requestId)
		if err != nil {
			return err
		}
		heldTotal := totalVoucherHold(held)
		// A request that never reserved a voucher must never spend one here.
		// VOUCHER_ENABLED=false skips the reserve entirely, and a settlement-time
		// purchase would bypass the flag and silently discount a cash customer.
		reservedBefore, err := voucherReservedInTx(tx, requestId)
		if err != nil {
			return err
		}
		if !reservedBefore || (heldTotal <= 0 && actualQuota <= 0) {
			// Nothing to reconcile: record the zero share so replays short-circuit.
			return createVoucherSettleInTx(tx, userId, companyId, requestId, 0)
		}
		switch {
		case actualQuota > heldTotal:
			// Either an under-estimated charge or a hold released earlier; the
			// pool funds the shortfall either way.
			extra, _, err := reserveVoucherInTx(tx, userId, companyId, requestId, actualQuota-heldTotal)
			if err != nil {
				return err
			}
			share = heldTotal + extra
		case actualQuota < heldTotal:
			share = actualQuota
			if err := releaseVoucherHeldInTx(tx, requestId, userId, companyId, held, heldTotal-actualQuota, VoucherRedemptionRefund); err != nil {
				return err
			}
		default:
			share = heldTotal
		}
		return createVoucherSettleInTx(tx, userId, companyId, requestId, share)
	})
	if err != nil {
		return 0, err
	}
	return share, nil
}

// RefundVoucher returns every live hold for a failed request. It runs inside the
// caller's control flow (not an async goroutine) because a lost refund
// permanently consumes customer rebate money.
func RefundVoucher(requestId string) error {
	if strings.TrimSpace(requestId) == "" {
		return nil
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if _, alreadySettled, err := voucherSettleRecordInTx(tx, requestId); err != nil {
			return err
		} else if alreadySettled {
			// The charge was already committed; refunding the hold on top of it
			// would hand back quota that was legitimately spent.
			return nil
		}
		held, err := voucherHoldInTx(tx, requestId)
		if err != nil {
			return err
		}
		total := totalVoucherHold(held)
		if total <= 0 {
			// Already released (repeated refund); releasing again would credit the
			// pool for quota it never held back.
			return nil
		}
		return releaseVoucherHeldInTx(tx, requestId, held[0].UserId, held[0].CompanyId, held, total, VoucherRedemptionRefund)
	})
}

// reserveVoucherInTx spends additional voucher quota. The caller must have
// already established that no reservation exists for this request.
func reserveVoucherInTx(tx *gorm.DB, userId, companyId int, requestId string, need int) (int, []VoucherAllocation, error) {
	if need <= 0 {
		return 0, nil, nil
	}
	now := common.GetTimestamp()
	var vouchers []UserVoucher
	if err := lockForUpdate(tx).
		Where("user_id = ? AND company_id = ? AND status = ? AND expires_at > ? AND remaining_quota > 0",
			userId, companyId, UserVoucherStatusActive, now).
		Order("expires_at asc, id asc").Find(&vouchers).Error; err != nil {
		return 0, nil, err
	}
	reserved := 0
	remaining := need
	allocations := make([]VoucherAllocation, 0, len(vouchers))
	for _, voucher := range vouchers {
		if remaining <= 0 {
			break
		}
		take := voucher.RemainingQuota
		if take > remaining {
			take = remaining
		}
		if take <= 0 {
			continue
		}
		applied, err := applyVoucherDeltaInTx(tx, voucher.Id, -take)
		if err != nil {
			return 0, nil, err
		}
		if !applied {
			// Another request consumed this batch first; try the next one.
			continue
		}
		redemption := VoucherRedemption{
			RequestId:     requestId,
			UserVoucherId: voucher.Id,
			UserId:        userId,
			CompanyId:     companyId,
			Quota:         take,
			EntryType:     VoucherRedemptionReserve,
			Seq:           nextVoucherRedemptionSeqInTx(tx, requestId, voucher.Id, VoucherRedemptionReserve),
		}
		if err := tx.Create(&redemption).Error; err != nil {
			return 0, nil, err
		}
		allocations = append(allocations, VoucherAllocation{UserVoucherId: voucher.Id, Quota: take})
		reserved += take
		remaining -= take
	}
	return reserved, allocations, nil
}

// nextVoucherRedemptionSeqInTx returns the next sequence slot for a
// (request, voucher, entry type) triple. The append-only hook forbids updating an
// existing row to accumulate amounts, so a settlement top-up appends a new row
// with the next sequence number instead.
func nextVoucherRedemptionSeqInTx(tx *gorm.DB, requestId string, userVoucherId int, entryType string) int {
	var maxSeq int
	_ = tx.Model(&VoucherRedemption{}).
		Where("request_id = ? AND user_voucher_id = ? AND entry_type = ?", requestId, userVoucherId, entryType).
		Select("COALESCE(MAX(seq), -1)").Scan(&maxSeq).Error
	return maxSeq + 1
}

// releaseVoucherHeldInTx returns unused hold quota in reverse reservation order.
// Releasing forward would refund the earliest-expiring batch and strand a later
// one, which contradicts the "expiring first" spend order customers see. It also
// writes the release rows so the net hold drops to zero; without those rows a
// repeat caller would see the original reserve rows and release twice.
func releaseVoucherHeldInTx(tx *gorm.DB, requestId string, userId, companyId int, held []VoucherRedemption, excess int, entryType string) error {
	if excess <= 0 {
		return nil
	}
	remaining := excess
	// held is ordered by id asc (reservation order), so walk backwards.
	for index := len(held) - 1; index >= 0; index-- {
		if remaining <= 0 {
			break
		}
		item := held[index]
		give := item.Quota
		if give > remaining {
			give = remaining
		}
		if give <= 0 {
			continue
		}
		refund := VoucherRedemption{
			RequestId:     requestId,
			UserVoucherId: item.UserVoucherId,
			UserId:        userId,
			CompanyId:     companyId,
			Quota:         -give,
			EntryType:     entryType,
			Seq:           nextVoucherRedemptionSeqInTx(tx, requestId, item.UserVoucherId, entryType),
		}
		if err := tx.Create(&refund).Error; err != nil {
			return err
		}
		applied, err := applyVoucherDeltaInTx(tx, item.UserVoucherId, give)
		if err != nil {
			return err
		}
		if !applied {
			// The batch cannot accept the credit (for example finance revoked it and
			// wrote off the remaining balance). Failing here rolls the ledger row back
			// so the anomaly is visible and retryable instead of silently losing the
			// quota while reporting success.
			return fmt.Errorf("voucher %d cannot accept a %d quota release (request %s): the batch balance was closed",
				item.UserVoucherId, give, requestId)
		}
		remaining -= give
	}
	return nil
}

// voucherHoldInTx returns the live (net) hold of one request in reservation
// order. Reserve rows are append-only, so a released hold keeps its original
// rows; subtracting every release type is the only way to know what is still
// held. Skipping this makes a repeated refund credit the pool twice and makes a
// post-refund settlement believe a released hold still covers the request.
//
// The aggregate is computed in Go rather than with GROUP BY/HAVING: PostgreSQL
// refuses FOR UPDATE together with GROUP BY, and locking the ledger rows is what
// serializes concurrent settle/refund of the same request.
func voucherHoldInTx(tx *gorm.DB, requestId string) ([]VoucherRedemption, error) {
	rows := make([]VoucherRedemption, 0, 4)
	if err := lockForUpdate(tx).
		Where("request_id = ? AND entry_type IN ?", requestId,
			[]string{VoucherRedemptionReserve, VoucherRedemptionRefund, VoucherRedemptionCompensate}).
		Order("id asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	net := make(map[string]int, len(rows))
	holders := make(map[string]VoucherRedemption, len(rows))
	// order keeps first-appearance sequence, which IS the reservation order: a
	// batch that expires sooner can be issued later, so sorting by voucher id
	// would release the wrong batch and contradict the "expiring first" promise.
	order := make([]string, 0, len(rows))
	for _, row := range rows {
		key := fmt.Sprintf("%d:%d:%d", row.UserVoucherId, row.UserId, row.CompanyId)
		if _, ok := holders[key]; !ok {
			holders[key] = row
			order = append(order, key)
		}
		net[key] += row.Quota
	}
	held := make([]VoucherRedemption, 0, len(order))
	for _, key := range order {
		if net[key] <= 0 {
			continue
		}
		row := holders[key]
		held = append(held, VoucherRedemption{
			RequestId:     requestId,
			UserVoucherId: row.UserVoucherId,
			UserId:        row.UserId,
			CompanyId:     row.CompanyId,
			Quota:         net[key],
		})
	}
	return held, nil
}

// totalVoucherHold sums a live hold into its covered quota, plus the flattened
// per-batch allocations callers need.
func totalVoucherHold(held []VoucherRedemption) int {
	total := 0
	for _, item := range held {
		if item.Quota > 0 {
			total += item.Quota
		}
	}
	return total
}

// voucherReservedInTx reports whether the request ever took a voucher hold, even
// one that was fully released. Settlement uses it to distinguish "the pool paid
// and the excess came back" (top up allowed) from "the pool was never involved"
// (top up forbidden, otherwise the feature flag could be bypassed).
func voucherReservedInTx(tx *gorm.DB, requestId string) (bool, error) {
	var count int64
	if err := tx.Model(&VoucherRedemption{}).
		Where("request_id = ? AND entry_type = ?", requestId, VoucherRedemptionReserve).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// voucherAllocations flattens a live hold for reporting.
func voucherAllocations(held []VoucherRedemption) []VoucherAllocation {
	allocations := make([]VoucherAllocation, 0, len(held))
	for _, item := range held {
		if item.Quota <= 0 {
			continue
		}
		allocations = append(allocations, VoucherAllocation{UserVoucherId: item.UserVoucherId, Quota: item.Quota})
	}
	return allocations
}

// voucherSettleRecordInTx reports the recorded settle share for a request.
func voucherSettleRecordInTx(tx *gorm.DB, requestId string) (int, bool, error) {
	var rows []VoucherRedemption
	if err := tx.Where("request_id = ? AND entry_type = ?", requestId, VoucherRedemptionSettle).
		Limit(1).Find(&rows).Error; err != nil {
		return 0, false, err
	}
	if len(rows) == 0 {
		return 0, false, nil
	}
	return rows[0].Quota, true, nil
}

func createVoucherSettleInTx(tx *gorm.DB, userId, companyId int, requestId string, share int) error {
	settle := VoucherRedemption{
		RequestId:     requestId,
		UserVoucherId: 0,
		UserId:        userId,
		CompanyId:     companyId,
		Quota:         share,
		EntryType:     VoucherRedemptionSettle,
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&settle).Error
}

// applyVoucherDeltaInTx moves quota between remaining and used on one batch.
// The conditional update is the concurrency guard: a batch cannot go negative
// even when several projects draw from the same enterprise pool.
func applyVoucherDeltaInTx(tx *gorm.DB, userVoucherId int, delta int) (bool, error) {
	if delta == 0 {
		return false, nil
	}
	query := tx.Model(&UserVoucher{}).Where("id = ?", userVoucherId)
	if delta < 0 {
		query = query.Where("remaining_quota >= ?", -delta)
	} else {
		query = query.Where("remaining_quota + ? <= amount_quota", delta)
	}
	result := query.Updates(map[string]interface{}{
		"remaining_quota": gorm.Expr("remaining_quota + ?", delta),
		"used_quota":      gorm.Expr("used_quota - ?", delta),
	})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected != 1 {
		return false, nil
	}
	// Keep batch status in step with its balance so listing and expiry queries
	// never advertise an empty batch as available.
	if delta < 0 {
		return true, tx.Model(&UserVoucher{}).
			Where("id = ? AND remaining_quota = 0", userVoucherId).
			Update("status", UserVoucherStatusExhausted).Error
	}
	return true, tx.Model(&UserVoucher{}).
		Where("id = ? AND remaining_quota > 0 AND status = ?", userVoucherId, UserVoucherStatusExhausted).
		Update("status", UserVoucherStatusActive).Error
}

// CompensateOrphanVoucherReservations refunds holds whose request never settled
// or refunded. A crashed process would otherwise consume customer rebate money
// forever; this scan is the only recovery path, so it stays limited to vouchers
// and never touches wallet balances.
func CompensateOrphanVoucherReservations(now int64) (int64, error) {
	if now <= 0 {
		now = common.GetTimestamp()
	}
	cutoff := now - voucherReserveExpiryGraceSeconds
	requestIds := make([]string, 0)
	if err := DB.Model(&VoucherRedemption{}).
		Select("DISTINCT request_id").
		Where("entry_type = ? AND created_at <= ?", VoucherRedemptionReserve, cutoff).
		Pluck("request_id", &requestIds).Error; err != nil {
		return 0, err
	}
	compensated := int64(0)
	for _, requestId := range requestIds {
		done, err := compensateOrphanVoucherReservation(requestId)
		if err != nil {
			common.SysError(fmt.Sprintf("voucher orphan compensation failed for request %s: %v", requestId, err))
			continue
		}
		if done {
			compensated++
		}
	}
	return compensated, nil
}

func compensateOrphanVoucherReservation(requestId string) (bool, error) {
	done := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		if _, settled, err := voucherSettleRecordInTx(tx, requestId); err != nil {
			return err
		} else if settled {
			return nil
		}
		held, err := voucherHoldInTx(tx, requestId)
		if err != nil {
			return err
		}
		total := totalVoucherHold(held)
		if total <= 0 {
			// A normal RefundVoucher already released this hold; compensating
			// again would credit quota that was never returned.
			return nil
		}
		if err := releaseVoucherHeldInTx(tx, requestId, held[0].UserId, held[0].CompanyId, held, total, VoucherRedemptionCompensate); err != nil {
			return err
		}
		// System-triggered recovery has no interactive actor, so the event is
		// written directly rather than through the actor-validated helper.
		event := BusinessAuditEvent{
			ActorUserId:  0,
			ActorName:    "system:voucher_orphan_scan",
			RoleSnapshot: "system",
			Action:       "finance.voucher.reserve.compensate",
			Resource:     "voucher_redemption",
			Reason:       fmt.Sprintf("orphan voucher reserve compensation for request %s (%d quota)", requestId, total),
			AfterValue:   common.GetJsonString(held),
		}
		if err := tx.Create(&event).Error; err != nil {
			return err
		}
		done = true
		return nil
	})
	return done, err
}

// VoucherSettledShare reports the voucher share already recorded for a request
// so callers can derive the cash share without re-running settlement.
func VoucherSettledShare(requestId string) (int, error) {
	if strings.TrimSpace(requestId) == "" {
		return 0, nil
	}
	var share int
	err := DB.Model(&VoucherRedemption{}).
		Where("request_id = ? AND entry_type = ?", requestId, VoucherRedemptionSettle).
		Select("COALESCE(MAX(quota), 0)").Scan(&share).Error
	return share, err
}

// VoucherConsumedQuotaByCompany totals net voucher spend for a company within a
// window. It backs the statement discrepancy line: a difference between this
// figure and the BusinessConsumption voucher column means a best-effort
// consumption projection was lost and needs reconciliation.
func VoucherConsumedQuotaByCompany(companyId int, startAt, endAt int64) (int64, error) {
	return voucherConsumedQuotaByCompany(DB, companyId, startAt, endAt)
}

// voucherConsumedQuotaByCompany accepts the caller's handle so statement
// generation can read inside its own transaction instead of opening a second
// connection (which deadlocks on SQLite).
//
// Only hold movements count: a reserve added quota to the pool's spend, and a
// refund/compensation gave an unused hold back. A revoke voids balance that was
// never held for a request, so including it would make voiding an unused batch
// look like negative consumption and break the statement reconciliation. Settle
// rows are a restatement of the hold, not a movement, so they are excluded too.
func voucherConsumedQuotaByCompany(db *gorm.DB, companyId int, startAt, endAt int64) (int64, error) {
	query := db.Model(&VoucherRedemption{}).
		Where("company_id = ? AND entry_type IN ?", companyId,
			[]string{VoucherRedemptionReserve, VoucherRedemptionRefund, VoucherRedemptionCompensate})
	if startAt > 0 {
		query = query.Where("created_at >= ?", startAt)
	}
	if endAt > 0 {
		query = query.Where("created_at < ?", endAt)
	}
	var net int64
	err := query.Select("COALESCE(SUM(quota), 0)").Scan(&net).Error
	return net, err
}

// ExpiredVoucherQuotaByCompany totals unspent quota of batches that expired in
// the window, so a statement can explain why issued vouchers were not consumed.
func ExpiredVoucherQuotaByCompany(companyId int, startAt, endAt int64) (int64, error) {
	return expiredVoucherQuotaByCompany(DB, companyId, startAt, endAt)
}

func expiredVoucherQuotaByCompany(db *gorm.DB, companyId int, startAt, endAt int64) (int64, error) {
	query := db.Model(&UserVoucher{}).
		Where("company_id = ? AND status = ? AND remaining_quota > 0", companyId, UserVoucherStatusExpired)
	if startAt > 0 {
		query = query.Where("expires_at >= ?", startAt)
	}
	if endAt > 0 {
		query = query.Where("expires_at <= ?", endAt)
	}
	var total int64
	err := query.Select("COALESCE(SUM(remaining_quota), 0)").Scan(&total).Error
	return total, err
}

// GetVoucherBalanceOfBatch reloads one batch, used by settlement tests and the
// admin voucher detail view.
func GetVoucherBalanceOfBatch(id int) (*UserVoucher, error) {
	if id <= 0 {
		return nil, errors.New("invalid voucher id")
	}
	var voucher UserVoucher
	if err := DB.First(&voucher, id).Error; err != nil {
		return nil, err
	}
	return &voucher, nil
}
