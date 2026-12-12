package service

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// voucherEnabled reports whether rebate vouchers participate in billing.
// Operators can switch the feature off without a schema rollback: sums then stay
// at paid_quota == quota because no voucher quota is ever recorded.
func voucherEnabled() bool {
	return common.GetEnvOrDefaultBool("VOUCHER_ENABLED", true)
}

// ReserveVoucherQuota holds voucher quota for one request and returns the amount
// actually covered. It is intentionally best-effort: a voucher problem must not
// block a paid request, so failures degrade to a fully cash-funded charge.
//
// Only project tokens can spend vouchers. The business project runtime policy is
// set during token authentication exactly when token.ProjectId > 0, so a nil
// policy reliably means "personal token" without an extra query.
func ReserveVoucherQuota(c interface{ GetInt(string) int }, relayInfo *relaycommon.RelayInfo, requestID string, preConsumedQuota int) int {
	_ = c
	if !voucherEnabled() || relayInfo == nil || preConsumedQuota <= 0 {
		return 0
	}
	if relayInfo.VoucherCompanyId <= 0 {
		return 0
	}
	reserved, _, err := model.ReserveVoucher(relayInfo.UserId, relayInfo.VoucherCompanyId, requestID, preConsumedQuota)
	if err != nil {
		common.SysError(fmt.Sprintf("voucher reserve failed (userId=%d, companyId=%d, requestId=%s): %v",
			relayInfo.UserId, relayInfo.VoucherCompanyId, requestID, err))
		return 0
	}
	if reserved > preConsumedQuota {
		// Defensive clamp: the pool must never cover more than the request.
		reserved = preConsumedQuota
	}
	return reserved
}

// SettleVoucherQuota reconciles the hold against the final charge and returns the
// voucher share to exclude from cash settlement. A settlement failure is logged
// and treated as "no voucher contribution" so the customer is never undercharged
// because of a voucher bookkeeping problem.
func SettleVoucherQuota(relayInfo *relaycommon.RelayInfo, requestID string, actualQuota int) int {
	if relayInfo == nil || requestID == "" {
		return 0
	}
	if relayInfo.VoucherPreConsumedQuota <= 0 && relayInfo.VoucherCompanyId <= 0 {
		return 0
	}
	// Mark the attempt before doing any work: once settlement runs, the hold is no
	// longer a reliable proxy for what the pool paid. A failure or a legitimate
	// zero share must both report zero, because cash was charged the full amount.
	relayInfo.VoucherSettleAttempted = true
	share, err := model.SettleVoucher(relayInfo.UserId, relayInfo.VoucherCompanyId, requestID, actualQuota)
	if err != nil {
		common.SysError(fmt.Sprintf("voucher settle failed (userId=%d, requestId=%s): %v",
			relayInfo.UserId, requestID, err))
		return 0
	}
	if share > actualQuota {
		share = actualQuota
	}
	relayInfo.VoucherSettledQuota = share
	return share
}

// RefundVoucherQuota releases every hold for a failed request. It is synchronous
// and idempotent by request id: a lost refund permanently consumes rebate money.
func RefundVoucherQuota(relayInfo *relaycommon.RelayInfo, requestID string) {
	if relayInfo == nil || requestID == "" {
		return
	}
	if relayInfo.VoucherPreConsumedQuota <= 0 {
		return
	}
	if err := model.RefundVoucher(requestID); err != nil {
		common.SysError(fmt.Sprintf("voucher refund failed (userId=%d, requestId=%s): %v",
			relayInfo.UserId, requestID, err))
	}
}
