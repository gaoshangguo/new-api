package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const (
	BillingSourceWallet       = "wallet"
	BillingSourceSubscription = "subscription"
)

// PreConsumeBilling 根据用户计费偏好创建 BillingSession 并执行预扣费。
// 会话存储在 relayInfo.Billing 上，供后续 Settle / Refund 使用。
func PreConsumeBilling(c *gin.Context, preConsumedQuota int, relayInfo *relaycommon.RelayInfo) *types.NewAPIError {
	if relayInfo == nil {
		return types.NewErrorWithStatusCode(
			fmt.Errorf("relay info is required"),
			types.ErrorCodeInvalidRequest,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if relayInfo != nil && relayInfo.QuotaClamp != nil {
		return types.NewErrorWithStatusCode(
			relayInfo.QuotaClamp,
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if preConsumedQuota < 0 {
		return types.NewErrorWithStatusCode(
			fmt.Errorf("pre-consume quota cannot be negative: %d", preConsumedQuota),
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}

	requestID := relayInfo.RequestId
	if requestID == "" {
		requestID = c.GetString(common.RequestIdKey)
	}
	if requestID == "" {
		requestID = common.NewRequestId()
	}
	relayInfo.RequestId = requestID
	c.Set(common.RequestIdKey, requestID)

	// Rebate vouchers are peeled off before cash funding. Spending them first
	// makes the effective order voucher -> subscription -> wallet without
	// touching NewBillingSession, and it keeps the project budget and token
	// budget cash-only because both receive the reduced amount.
	// Only project tokens can spend vouchers: the runtime policy is set during
	// token authentication exactly when token.ProjectId > 0.
	projectRuntime, _ := common.GetContextKeyType[*model.BusinessProjectRuntimePolicy](
		c, constant.ContextKeyBusinessProjectRuntime)
	voucherQuota := 0
	if projectRuntime != nil {
		relayInfo.VoucherCompanyId = projectRuntime.CompanyId
		voucherQuota = ReserveVoucherQuota(c, relayInfo, requestID, preConsumedQuota)
		relayInfo.VoucherPreConsumedQuota = voucherQuota
	}
	cashQuota := preConsumedQuota - voucherQuota
	if cashQuota < 0 {
		cashQuota = 0
	}

	// A capped project requires a positive cash hold, but a fully voucher-covered
	// request legitimately has none; in that case the voucher hold is the only
	// reservation and the budget guard already has nothing to protect.
	if cashQuota > 0 {
		if err := model.ReserveBusinessProjectBudget(relayInfo.TokenId, relayInfo.UserId, requestID, cashQuota); err != nil {
			if errors.Is(err, model.ErrBusinessProjectDisabled) ||
				errors.Is(err, model.ErrBusinessProjectTokenBinding) ||
				errors.Is(err, model.ErrBusinessProjectLimitConfiguration) ||
				errors.Is(err, model.ErrBusinessProjectBudgetExceeded) ||
				errors.Is(err, model.ErrBusinessProjectBudgetEstimate) {
				RefundVoucherQuota(relayInfo, requestID)
				return types.NewErrorWithStatusCode(
					err,
					types.ErrorCodeAccessDenied,
					http.StatusForbidden,
					types.ErrOptionWithSkipRetry(),
					types.ErrOptionWithNoRecordErrorLog(),
				)
			}
			RefundVoucherQuota(relayInfo, requestID)
			return types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
		}
	}
	session, apiErr := NewBillingSession(c, relayInfo, cashQuota)
	if apiErr != nil {
		// A voucher hold is already taken; release it so a rejected payment does
		// not consume rebate money.
		RefundVoucherQuota(relayInfo, requestID)
		if err := model.ReleaseBusinessProjectBudgetReservation(relayInfo.TokenId, relayInfo.UserId, requestID); err != nil {
			common.SysError("failed to release project budget reservation after pre-consume failure: " + err.Error())
		}
		return apiErr
	}
	relayInfo.Billing = session
	return nil
}

// ---------------------------------------------------------------------------
// SettleBilling — 后结算辅助函数
// ---------------------------------------------------------------------------

// SettleBilling 执行计费结算。如果 RelayInfo 上有 BillingSession 则通过 session 结算，
// 否则回退到旧的 PostConsumeQuota 路径（兼容按次计费等场景）。
//
// Vouchers settle first: their share is removed from the amount handed to the
// cash funding source, so the customer is only charged the money the rebate did
// not cover. A voucher failure never blocks cash settlement.
func SettleBilling(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, actualQuota int) error {
	voucherShare := SettleVoucherQuota(relayInfo, relayInfo.RequestId, actualQuota)
	cashQuota := actualQuota - voucherShare
	if cashQuota < 0 {
		cashQuota = 0
	}

	if relayInfo.Billing != nil {
		preConsumed := relayInfo.Billing.GetPreConsumedQuota()
		delta := cashQuota - preConsumed

		if delta > 0 {
			logger.LogInfo(ctx, fmt.Sprintf("预扣费后补扣费：%s（实际消耗：%s，券抵扣：%s，现金：%s，预扣费：%s）",
				logger.FormatQuota(delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(voucherShare),
				logger.FormatQuota(cashQuota),
				logger.FormatQuota(preConsumed),
			))
		} else if delta < 0 {
			logger.LogInfo(ctx, fmt.Sprintf("预扣费后返还扣费：%s（实际消耗：%s，券抵扣：%s，现金：%s，预扣费：%s）",
				logger.FormatQuota(-delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(voucherShare),
				logger.FormatQuota(cashQuota),
				logger.FormatQuota(preConsumed),
			))
		} else {
			logger.LogInfo(ctx, fmt.Sprintf("预扣费与实际消耗一致，无需调整：%s（券抵扣：%s，现金：%s）",
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(voucherShare),
				logger.FormatQuota(cashQuota),
			))
		}

		if err := relayInfo.Billing.Settle(cashQuota); err != nil {
			return err
		}

		// 发送额度通知（订阅计费使用订阅剩余额度）
		if cashQuota != 0 {
			if relayInfo.BillingSource == BillingSourceSubscription {
				checkAndSendSubscriptionQuotaNotify(relayInfo)
			} else {
				checkAndSendQuotaNotify(relayInfo, cashQuota-preConsumed, preConsumed)
			}
		}
		return nil
	}

	// 回退：无 BillingSession 时使用旧路径
	quotaDelta := cashQuota - relayInfo.FinalPreConsumedQuota
	if quotaDelta != 0 {
		return PostConsumeQuota(relayInfo, quotaDelta, relayInfo.FinalPreConsumedQuota, true)
	}
	return nil
}

// VoucherShareOf returns the voucher quota that offset a request, so callers
// recording usage can split total from cash. Once settlement has run, its result
// is authoritative even when it is zero: a failure or a legitimate zero share
// still means cash paid the whole charge, so reporting the pre-consume hold would
// make UsedQuota and the project projection under-count real cash revenue.
//
// The hold is only used before settlement exists at all (direct PostConsumeQuota
// paths such as a violation fee). Those charge the full amount in cash and settle
// the voucher hold separately, so the cash figure stays correct there.
func VoucherShareOf(relayInfo *relaycommon.RelayInfo, actualQuota int) int {
	if relayInfo == nil {
		return 0
	}
	share := relayInfo.VoucherSettledQuota
	if share <= 0 && !relayInfo.VoucherSettleAttempted && relayInfo.VoucherPreConsumedQuota > 0 {
		share = relayInfo.VoucherPreConsumedQuota
	}
	if share > actualQuota {
		share = actualQuota
	}
	if share < 0 {
		share = 0
	}
	return share
}
