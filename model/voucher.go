package model

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	VoucherGrantStatusPending  = "pending"
	VoucherGrantStatusApproved = "approved"
	VoucherGrantStatusRejected = "rejected"

	UserVoucherStatusActive    = "active"
	UserVoucherStatusExhausted = "exhausted"
	UserVoucherStatusExpired   = "expired"
	UserVoucherStatusRevoked   = "revoked"

	VoucherRedemptionReserve    = "reserve"
	VoucherRedemptionSettle     = "settle"
	VoucherRedemptionRefund     = "refund"
	VoucherRedemptionRevoke     = "revoke"
	VoucherRedemptionCompensate = "compensate"
)

var (
	ErrVoucherGrantNotPending   = errors.New("voucher grant is not pending review")
	ErrVoucherExternalDuplicate = errors.New("a voucher grant with this external reference already exists")
	ErrVoucherNotActive         = errors.New("voucher is not active")
	ErrVoucherCompanyMismatch   = errors.New("voucher does not belong to this enterprise")
)

// VoucherGrant is the reviewed record of an offline-computed rebate. It is the
// only way a voucher enters the system: a finance entry operator records the
// currency amount, and a separate approver turns it into a UserVoucher batch.
// The voucher is never credited to User.Quota, so rebate money can never be
// mistaken for a cash top-up.
type VoucherGrant struct {
	Id                int             `json:"id"`
	CompanyId         int             `json:"company_id" gorm:"index"`
	BeneficiaryUserId int             `json:"beneficiary_user_id" gorm:"index"`
	InputAmount       decimal.Decimal `json:"input_amount" gorm:"type:decimal(18,6)"`
	Currency          string          `json:"currency" gorm:"size:8"`
	AmountQuota       int             `json:"amount_quota" gorm:"index"`
	// ExternalReference is the offline rebate voucher number. It is unique so
	// the same offline rebate cannot be entered twice and become a second grant.
	ExternalReference string `json:"external_reference" gorm:"size:128;uniqueIndex:idx_voucher_grant_external"`
	Reason            string `json:"reason" gorm:"size:255"`
	Note              string `json:"note" gorm:"type:text"`
	ExpiresAt         int64  `json:"expires_at" gorm:"index"`
	Status            string `json:"status" gorm:"size:24;index"`
	CreatedBy         int    `json:"created_by"`
	ApprovedBy        int    `json:"approved_by"`
	RejectedBy        int    `json:"rejected_by"`
	RejectionReason   string `json:"rejection_reason" gorm:"size:255"`
	CreatedAt         int64  `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt         int64  `json:"updated_at" gorm:"autoUpdateTime"`
}

func (*VoucherGrant) TableName() string {
	return "voucher_grants"
}

// UserVoucher is one issued batch. A customer may hold several batches with
// different expiry dates, so the balance is per batch and spent in expiry order.
type UserVoucher struct {
	Id             int    `json:"id"`
	GrantId        int    `json:"grant_id" gorm:"index"`
	UserId         int    `json:"user_id" gorm:"index;index:idx_user_voucher_active,priority:1"`
	CompanyId      int    `json:"company_id" gorm:"index"`
	AmountQuota    int    `json:"amount_quota"`
	RemainingQuota int    `json:"remaining_quota"`
	UsedQuota      int    `json:"used_quota"`
	ExpiresAt      int64  `json:"expires_at" gorm:"index;index:idx_user_voucher_active,priority:2"`
	Status         string `json:"status" gorm:"size:16;index;index:idx_user_voucher_active,priority:3"`
	CreatedAt      int64  `json:"created_at" gorm:"autoCreateTime"`
}

func (*UserVoucher) TableName() string {
	return "user_vouchers"
}

// VoucherRedemption is the append-only voucher ledger. It is the authoritative
// record of what the voucher pool actually did; it is deliberately NOT the
// source of billing settlement because BusinessConsumption is best-effort.
// The compound unique index makes every stage idempotent per request+voucher so
// retries cannot double-spend or double-refund.
type VoucherRedemption struct {
	Id            int    `json:"id"`
	RequestId     string `json:"request_id" gorm:"size:64;uniqueIndex:idx_voucher_redemption,priority:1"`
	UserVoucherId int    `json:"user_voucher_id" gorm:"index;uniqueIndex:idx_voucher_redemption,priority:2"`
	UserId        int    `json:"user_id" gorm:"index"`
	CompanyId     int    `json:"company_id" gorm:"index"`
	Quota         int    `json:"quota"`
	EntryType     string `json:"entry_type" gorm:"size:16;uniqueIndex:idx_voucher_redemption,priority:3"`
	// Seq distinguishes multiple movements of the same kind between one request
	// and one voucher (an initial hold plus settlement top-ups, or several
	// partial releases). Combined with the unique index it keeps every write
	// idempotent without needing updates, which the append-only hook forbids.
	Seq       int   `json:"seq" gorm:"default:0;uniqueIndex:idx_voucher_redemption,priority:4"`
	CreatedAt int64 `json:"created_at" gorm:"autoCreateTime;index"`
}

func (*VoucherRedemption) TableName() string {
	return "voucher_redemptions"
}

func (VoucherRedemption) BeforeUpdate(*gorm.DB) error {
	return errors.New("voucher redemptions are append-only")
}

func (VoucherRedemption) BeforeDelete(*gorm.DB) error {
	return errors.New("voucher redemptions are append-only")
}

// VoucherSummary is the customer-facing voucher position.
type VoucherSummary struct {
	AvailableQuota int64 `json:"available_quota"`
	UsedQuota      int64 `json:"used_quota"`
	ExpiredQuota   int64 `json:"expired_quota"`
}

// voucherGrantQuotaForAmount converts a rebate amount entered in currency into
// quota units. QuotaPerUnit means "quota units per USD", so an amount in any
// other currency must first be divided by the USD rate: recording ¥1000 as
// 1000 * QuotaPerUnit would issue a voucher worth ¥7300 at a 7.3 rate, i.e. a
// 7.3x rebate overpayment. The conversion stays strict so an oversized rebate
// fails loudly instead of clamping to a wrong amount.
func voucherGrantQuotaForAmount(currency string, amount decimal.Decimal) (int, error) {
	if currency == "" || currency == operation_setting.QuotaDisplayTypeUSD {
		return common.QuotaFromDecimalStrict(amount.Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
	}
	var rate float64
	switch currency {
	case operation_setting.QuotaDisplayTypeCNY:
		rate = operation_setting.USDExchangeRate
	case operation_setting.QuotaDisplayTypeCustom:
		rate = operation_setting.GetGeneralSetting().CustomCurrencyExchangeRate
	default:
		return 0, fmt.Errorf("unsupported voucher currency %q: only %s, %s, and CUSTOM are configured",
			currency, operation_setting.QuotaDisplayTypeUSD, operation_setting.QuotaDisplayTypeCNY)
	}
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0, errors.New("voucher currency exchange rate is not configured")
	}
	usdAmount := amount.Div(decimal.NewFromFloat(rate))
	return common.QuotaFromDecimalStrict(usdAmount.Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
}

// CreateVoucherGrant records a finance operator's offline rebate as a pending
// grant. Amount conversion is strict: a value that would saturate the int32
// quota domain is rejected instead of silently clamped, because a clamped grant
// amount would misstate the customer's rebate.
func CreateVoucherGrant(req *VoucherGrant, actor BusinessActor) error {
	if req == nil {
		return errors.New("voucher grant is required")
	}
	req.ExternalReference = strings.TrimSpace(req.ExternalReference)
	req.Reason = strings.TrimSpace(req.Reason)
	req.Note = strings.TrimSpace(req.Note)
	req.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))
	if req.Currency == "" {
		// Default to the currency the platform bills in, so finance never has to
		// remember that an unlabelled amount is silently treated as USD.
		req.Currency = operation_setting.GetDisplayCurrencyCode()
	}
	if req.CompanyId <= 0 || req.BeneficiaryUserId <= 0 || req.ExternalReference == "" || req.Reason == "" {
		return errors.New("company, beneficiary, external reference, and reason are required")
	}
	if !actor.valid() || req.CreatedBy != actor.UserId {
		return errors.New("invalid voucher grant creator")
	}
	if !req.InputAmount.IsPositive() {
		return errors.New("voucher amount must be positive")
	}
	quota, err := voucherGrantQuotaForAmount(req.Currency, req.InputAmount)
	if err != nil {
		return err
	}
	if quota <= 0 {
		return errors.New("voucher amount is too small to represent in quota units")
	}
	req.AmountQuota = quota
	if req.ExpiresAt <= common.GetTimestamp() {
		return errors.New("voucher expiry must be in the future")
	}
	req.Status = VoucherGrantStatusPending
	req.ApprovedBy = 0
	req.RejectedBy = 0
	req.RejectionReason = ""
	// The payload is bound straight from client JSON, so every server-owned field
	// is reset here: a caller must not squat primary keys, backdate the record
	// finance signs off on, or skip the audit timestamp.
	req.Id = 0
	req.CreatedAt = 0
	req.UpdatedAt = 0

	return DB.Transaction(func(tx *gorm.DB) error {
		var company Company
		if err := lockForUpdate(tx).First(&company, req.CompanyId).Error; err != nil {
			return err
		}
		if company.OwnerUserId != req.BeneficiaryUserId {
			return errors.New("voucher beneficiary must be the enterprise owner")
		}
		var existing int64
		if err := tx.Model(&VoucherGrant{}).
			Where("external_reference = ?", req.ExternalReference).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return ErrVoucherExternalDuplicate
		}
		if err := tx.Create(req).Error; err != nil {
			if isBusinessUniqueViolation(err) {
				return ErrVoucherExternalDuplicate
			}
			return err
		}
		return createBusinessAuditEvent(tx, actor, "finance.voucher_grant.create", "voucher_grant", req.Id, req.Reason, nil, req)
	})
}

// ApproveVoucherGrant issues the voucher batch. Maker and checker must differ,
// matching the manual balance adjustment control.
func ApproveVoucherGrant(id int, actor BusinessActor) (*UserVoucher, error) {
	if !actor.valid() {
		return nil, errors.New("invalid voucher grant approver")
	}
	var voucher UserVoucher
	err := DB.Transaction(func(tx *gorm.DB) error {
		var grant VoucherGrant
		if err := lockForUpdate(tx).First(&grant, id).Error; err != nil {
			return err
		}
		if grant.Status != VoucherGrantStatusPending {
			return ErrVoucherGrantNotPending
		}
		if grant.CreatedBy == actor.UserId {
			return errors.New("maker and checker must be different users")
		}
		if grant.ExpiresAt <= common.GetTimestamp() {
			return errors.New("voucher expiry has already passed")
		}
		update := tx.Model(&VoucherGrant{}).
			Where("id = ? AND status = ?", grant.Id, VoucherGrantStatusPending).
			Updates(map[string]interface{}{
				"status":      VoucherGrantStatusApproved,
				"approved_by": actor.UserId,
				"updated_at":  time.Now().Unix(),
			})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrVoucherGrantNotPending
		}
		voucher = UserVoucher{
			GrantId:        grant.Id,
			UserId:         grant.BeneficiaryUserId,
			CompanyId:      grant.CompanyId,
			AmountQuota:    grant.AmountQuota,
			RemainingQuota: grant.AmountQuota,
			ExpiresAt:      grant.ExpiresAt,
			Status:         UserVoucherStatusActive,
		}
		if err := tx.Create(&voucher).Error; err != nil {
			return err
		}
		grant.Status = VoucherGrantStatusApproved
		grant.ApprovedBy = actor.UserId
		return createBusinessAuditEvent(tx, actor, "finance.voucher_grant.approve", "voucher_grant", grant.Id, grant.Reason, nil, voucher)
	})
	if err != nil {
		return nil, err
	}
	return &voucher, nil
}

func RejectVoucherGrant(id int, rejectionReason string, actor BusinessActor) (*VoucherGrant, error) {
	rejectionReason = strings.TrimSpace(rejectionReason)
	if !actor.valid() || rejectionReason == "" {
		return nil, errors.New("reviewer and rejection reason are required")
	}
	var grant VoucherGrant
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).First(&grant, id).Error; err != nil {
			return err
		}
		previous := grant
		if grant.Status != VoucherGrantStatusPending {
			return ErrVoucherGrantNotPending
		}
		if grant.CreatedBy == actor.UserId {
			return errors.New("maker and checker must be different users")
		}
		update := tx.Model(&VoucherGrant{}).
			Where("id = ? AND status = ?", grant.Id, VoucherGrantStatusPending).
			Updates(map[string]interface{}{
				"status":           VoucherGrantStatusRejected,
				"rejected_by":      actor.UserId,
				"rejection_reason": rejectionReason,
				"updated_at":       time.Now().Unix(),
			})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrVoucherGrantNotPending
		}
		grant.Status = VoucherGrantStatusRejected
		grant.RejectedBy = actor.UserId
		grant.RejectionReason = rejectionReason
		return createBusinessAuditEvent(tx, actor, "finance.voucher_grant.reject", "voucher_grant", grant.Id, rejectionReason, previous, grant)
	})
	if err != nil {
		return nil, err
	}
	return &grant, nil
}

// RevokeUserVoucher voids an unused voucher batch. Expired batches are frozen:
// policy is that expiry is not reversed, so an already-expired batch cannot be
// resurrected and its RemainingQuota stays on the row for audit.
func RevokeUserVoucher(id int, reason string, actor BusinessActor) (*UserVoucher, error) {
	reason = strings.TrimSpace(reason)
	if !actor.valid() || reason == "" {
		return nil, errors.New("voucher and revoke reason are required")
	}
	var voucher UserVoucher
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).First(&voucher, id).Error; err != nil {
			return err
		}
		previous := voucher
		if voucher.Status == UserVoucherStatusExpired {
			return errors.New("an expired voucher cannot be revoked")
		}
		if voucher.Status != UserVoucherStatusActive {
			return ErrVoucherNotActive
		}
		update := tx.Model(&UserVoucher{}).
			Where("id = ? AND status = ?", voucher.Id, UserVoucherStatusActive).
			Update("status", UserVoucherStatusRevoked)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrVoucherNotActive
		}
		voucher.Status = UserVoucherStatusRevoked
		if voucher.RemainingQuota > 0 {
			redemption := VoucherRedemption{
				RequestId:     fmt.Sprintf("revoke:%d:%d", voucher.Id, common.GetTimestamp()),
				UserVoucherId: voucher.Id,
				UserId:        voucher.UserId,
				CompanyId:     voucher.CompanyId,
				Quota:         -voucher.RemainingQuota,
				EntryType:     VoucherRedemptionRevoke,
			}
			if err := tx.Create(&redemption).Error; err != nil {
				return err
			}
		}
		return createBusinessAuditEvent(tx, actor, "finance.voucher.revoke", "user_voucher", voucher.Id, reason, previous, voucher)
	})
	if err != nil {
		return nil, err
	}
	return &voucher, nil
}

// ExpireUserVouchers flips overdue active batches to expired. RemainingQuota is
// intentionally left untouched: the expiry policy is "not reversed", so the
// unspent amount must remain visible for reconciliation.
func ExpireUserVouchers(now int64) (int64, error) {
	if now <= 0 {
		now = common.GetTimestamp()
	}
	result := DB.Model(&UserVoucher{}).
		Where("status = ? AND expires_at > 0 AND expires_at <= ?", UserVoucherStatusActive, now).
		Update("status", UserVoucherStatusExpired)
	return result.RowsAffected, result.Error
}

// GetUserVoucherSummary reports the customer voucher position. Available only
// counts unexpired active batches so the figure matches what can still be spent.
func GetUserVoucherSummary(userId int) (*VoucherSummary, error) {
	if userId <= 0 {
		return nil, errors.New("invalid user id")
	}
	now := common.GetTimestamp()
	summary := &VoucherSummary{}
	if err := DB.Model(&UserVoucher{}).
		Where("user_id = ? AND status = ? AND expires_at > ?", userId, UserVoucherStatusActive, now).
		Select("COALESCE(SUM(remaining_quota), 0)").Scan(&summary.AvailableQuota).Error; err != nil {
		return nil, err
	}
	if err := DB.Model(&UserVoucher{}).
		Where("user_id = ?", userId).
		Select("COALESCE(SUM(used_quota), 0)").Scan(&summary.UsedQuota).Error; err != nil {
		return nil, err
	}
	if err := DB.Model(&UserVoucher{}).
		Where("user_id = ? AND status = ?", userId, UserVoucherStatusExpired).
		Select("COALESCE(SUM(remaining_quota), 0)").Scan(&summary.ExpiredQuota).Error; err != nil {
		return nil, err
	}
	return summary, nil
}

// VoucherGrantFilter and VoucherFilter back the finance list endpoints.
type VoucherGrantFilter struct {
	Status    string
	CompanyId int
	UserId    int
	Keyword   string
}

type VoucherFilter struct {
	Status    string
	CompanyId int
	UserId    int
}

func ListVoucherGrants(filter VoucherGrantFilter, startIdx, pageSize int) ([]*VoucherGrant, int64, error) {
	query := DB.Model(&VoucherGrant{}).Order("id desc")
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.CompanyId > 0 {
		query = query.Where("company_id = ?", filter.CompanyId)
	}
	if filter.UserId > 0 {
		query = query.Where("beneficiary_user_id = ?", filter.UserId)
	}
	if filter.Keyword != "" {
		query = query.Where("external_reference LIKE ? OR reason LIKE ?", "%"+filter.Keyword+"%", "%"+filter.Keyword+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]*VoucherGrant, 0)
	if err := query.Limit(pageSize).Offset(startIdx).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func ListUserVouchers(filter VoucherFilter, startIdx, pageSize int) ([]*UserVoucher, int64, error) {
	query := DB.Model(&UserVoucher{}).Order("expires_at asc, id asc")
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.CompanyId > 0 {
		query = query.Where("company_id = ?", filter.CompanyId)
	}
	if filter.UserId > 0 {
		query = query.Where("user_id = ?", filter.UserId)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]*UserVoucher, 0)
	if err := query.Limit(pageSize).Offset(startIdx).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}
