package model

import (
	"errors"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// DirectQuotaAdjustmentParams describes a wallet change an administrator applies
// immediately from user management, without going through the maker-checker
// request flow.
type DirectQuotaAdjustmentParams struct {
	UserId int
	// Delta is the signed change of the available balance. Removing quota is a
	// negative delta, so one code path covers granting and revoking.
	Delta int
	// TargetQuota, when set, replaces Delta: the balance is set to exactly this
	// value and the ledger records the resulting difference. "Override" must not
	// be expressed as a delta computed from a value read before the wallet lock,
	// or a concurrent charge would leave the wallet at something other than the
	// requested amount.
	TargetQuota *int
	// ExternalReference, Reason, and Note keep the change reconcilable in the
	// finance history; they are required because the ledger is append-only.
	ExternalReference string
	Reason            string
	Note              string
	Actor             BusinessActor
}

// ApplyDirectQuotaAdjustment changes a wallet balance and records the same
// auditable trail as a reviewed adjustment: an approved ManualCreditRequest row
// (so the change appears in the finance history and can be reversed), an
// append-only BalanceLedger row, and a business audit event.
//
// User management previously called IncreaseUserQuota/DecreaseUserQuota
// directly, which moved users.quota without any ledger row. The money then
// existed in the wallet but was invisible to the balance ledger, the statements,
// the finance exports and the assigned sales user's "credits last 30 days" —
// i.e. the platform held cash it could not account for.
//
// CreatedBy and ApprovedBy both name the operator on purpose: this path is
// explicitly not an independent review, and recording that honestly is more
// useful than pretending an approval happened.
func ApplyDirectQuotaAdjustment(params DirectQuotaAdjustmentParams) (*BalanceLedger, error) {
	params.Reason = strings.TrimSpace(params.Reason)
	params.Note = strings.TrimSpace(params.Note)
	params.ExternalReference = strings.TrimSpace(params.ExternalReference)
	if params.UserId <= 0 || !params.Actor.valid() {
		return nil, errors.New("customer and operator are required")
	}
	if params.ExternalReference == "" || params.Reason == "" || params.Note == "" {
		return nil, errors.New("external reference, reason, and note are required")
	}
	if params.TargetQuota != nil {
		if *params.TargetQuota < 0 || *params.TargetQuota > common.MaxQuota {
			return nil, errors.New("quota change is out of range")
		}
	} else {
		if params.Delta == 0 {
			return nil, errors.New("quota change must not be zero")
		}
		// Negating math.MinInt32 overflows back to itself, so it is rejected
		// explicitly instead of producing a negative amount upstream.
		if params.Delta == math.MinInt32 || params.Delta > common.MaxQuota || params.Delta < -common.MaxQuota {
			return nil, errors.New("quota change is out of range")
		}
	}

	var ledger BalanceLedger
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).First(&user, params.UserId).Error; err != nil {
			return err
		}
		delta := params.Delta
		if params.TargetQuota != nil {
			delta = *params.TargetQuota - user.Quota
			if delta == 0 {
				// An override to the current value is not a financial event, so it
				// must not leave an empty ledger row behind.
				return nil
			}
		}
		entryType := LedgerEntryManualCredit
		amount := delta
		if delta < 0 {
			entryType = LedgerEntryManualDebit
			amount = -delta
		}
		availableDelta, frozenDelta, err := manualAdjustmentChanges(entryType, amount, user.Quota, user.FrozenQuota)
		if err != nil {
			return err
		}
		newQuota := int64(user.Quota) + int64(availableDelta)
		if newQuota < 0 || newQuota > int64(common.MaxQuota) {
			return errors.New("quota change is out of range")
		}
		companyID, _, err := walletCompanyID(tx, params.UserId)
		if err != nil {
			return err
		}
		request := ManualCreditRequest{
			CompanyId:         companyID,
			UserId:            params.UserId,
			EntryType:         entryType,
			Amount:            amount,
			ExternalReference: params.ExternalReference,
			Reason:            params.Reason,
			Note:              params.Note,
			Status:            ManualAdjustmentStatusApproved,
			CreatedBy:         params.Actor.UserId,
			ApprovedBy:        params.Actor.UserId,
		}
		if err := tx.Create(&request).Error; err != nil {
			return err
		}
		if err := tx.Model(&User{}).Where("id = ?", user.Id).
			Update("quota", int(newQuota)).Error; err != nil {
			return err
		}
		ledger = BalanceLedger{
			CompanyId:                companyID,
			UserId:                   user.Id,
			Amount:                   availableDelta,
			BalanceSnapshotAvailable: true,
			BalanceBefore:            user.Quota,
			BalanceAfter:             int(newQuota),
			FrozenBefore:             user.FrozenQuota,
			FrozenAfter:              user.FrozenQuota + frozenDelta,
			EntryType:                entryType,
			ReferenceType:            "manual_credit_request",
			ReferenceId:              request.Id,
			ExternalReference:        params.ExternalReference,
			Reason:                   params.Reason,
			Note:                     params.Note,
			CreatedBy:                params.Actor.UserId,
			ApprovedBy:               params.Actor.UserId,
		}
		if err := tx.Create(&ledger).Error; err != nil {
			return err
		}
		return createBusinessAuditEvent(tx, params.Actor, "finance.adjustment.direct_apply", "manual_credit_request", request.Id, params.Reason, user.Quota, ledger)
	})
	if err != nil {
		return nil, err
	}
	if ledger.Id == 0 {
		return nil, nil
	}
	if ledger.Amount > 0 {
		RearmRecoveredUserLowBalance(ledger.UserId)
	}
	if err := updateUserCacheField(ledger.UserId, "Quota", ledger.BalanceAfter); err != nil {
		// The committed ledger and quota are authoritative; a cache refresh
		// failure must not make a successful adjustment look failed.
		common.SysError("failed to refresh user quota cache after a direct adjustment: " + err.Error())
	}
	return &ledger, nil
}
