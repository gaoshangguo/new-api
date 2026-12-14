package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// LogTaskConsumption 记录任务消费日志和统计信息（仅记录，不涉及实际扣费）。
// 实际扣费已由 BillingSession（PreConsumeBilling + SettleBilling）完成。
func LogTaskConsumption(c *gin.Context, info *relaycommon.RelayInfo) {
	tokenName := c.GetString("token_name")
	logContent := fmt.Sprintf("操作 %s", info.Action)
	// 支持任务仅按次计费
	if common.StringsContains(constant.TaskPricePatches, info.OriginModelName) {
		logContent = fmt.Sprintf("%s，按次计费", logContent)
	} else if info.VideoBillingSpec != nil {
		logContent = fmt.Sprintf("%s，按视频 token 计费（估算 %d tokens）", logContent, info.VideoBillingSpec.EstimatedTokens)
	} else {
		if otherRatios := info.PriceData.OtherRatios(); len(otherRatios) > 0 {
			var contents []string
			for key, ra := range otherRatios {
				if 1.0 != ra {
					contents = append(contents, fmt.Sprintf("%s: %.2f", key, ra))
				}
			}
			if len(contents) > 0 {
				logContent = fmt.Sprintf("%s, 计算参数：%s", logContent, strings.Join(contents, ", "))
			}
		}
	}
	other := make(map[string]interface{})
	other["is_task"] = true
	other["request_path"] = c.Request.URL.Path
	other["model_price"] = info.PriceData.ModelPrice
	if info.PriceData.ModelRatio > 0 {
		other["model_ratio"] = info.PriceData.ModelRatio
	}
	// 视频 token 计费：记录档位、估算 token 与冻结单价，便于对账。
	if spec := info.VideoBillingSpec; spec != nil {
		other["billing_mode"] = billing_setting.BillingModeVideoToken
		other["resolution"] = spec.Resolution
		other["video_tokens"] = spec.EstimatedTokens
		other["token_price"] = spec.TokenPrice
		other["token_source"] = "estimate"
	}
	if info.HasReferenceVideo {
		other["has_reference_video"] = true
	}
	// 记录客户端使用的别名：用户侧日志展示别名而不是真实目标模型名。
	if info.AliasName != "" {
		other["alias_name"] = info.AliasName
	}
	other["group_ratio"] = info.PriceData.GroupRatioInfo.GroupRatio
	if info.PriceData.GroupRatioInfo.HasSpecialRatio {
		other["user_group_ratio"] = info.PriceData.GroupRatioInfo.GroupSpecialRatio
	}
	if info.PriceData.PriceVersionId > 0 {
		other["price_version_id"] = info.PriceData.PriceVersionId
	}
	// P0-15 结构化路由轨迹：任务提交日志记录路由摘要（含管理端明细）。
	if trace := model.GetRoutingTrace(c); trace != nil {
		other["routing_trace"] = trace.RoutingSummary()
		other["routing"] = trace
	}
	if info.IsModelMapped {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = info.UpstreamModelName
	}
	attachQuotaSaturation(c, info, other)
	// Task charges are settled by the caller before this point, so the voucher
	// share is final. UsedQuota and the consume log are cash figures.
	voucherQuota := VoucherShareOf(info, info.PriceData.Quota)
	cashQuota := info.PriceData.Quota - voucherQuota
	appendVoucherBillingInfo(other, info, info.PriceData.Quota, voucherQuota)
	model.RecordConsumeLog(c, info.UserId, model.RecordConsumeLogParams{
		ChannelId:      info.ChannelId,
		ModelName:      info.OriginModelName,
		TokenName:      tokenName,
		Quota:          info.PriceData.Quota,
		VoucherQuota:   voucherQuota,
		Content:        logContent,
		TokenId:        info.TokenId,
		Group:          info.UsingGroup,
		Other:          other,
		PriceVersionId: info.PriceData.PriceVersionId,
	})
	model.UpdateUserUsedQuotaAndRequestCount(info.UserId, cashQuota)
	model.UpdateChannelUsedQuota(info.ChannelId, cashQuota)
	model.UpdateUserVoucherUsedQuota(info.UserId, voucherQuota)
}

// ---------------------------------------------------------------------------
// 异步任务计费辅助函数
// ---------------------------------------------------------------------------

// resolveTokenKey 通过 TokenId 运行时获取令牌 Key（用于 Redis 缓存操作）。
// 如果令牌已被删除或查询失败，返回空字符串。
func resolveTokenKey(ctx context.Context, tokenId int, taskID string) string {
	token, err := model.GetTokenById(tokenId)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("获取令牌 key 失败 (tokenId=%d, task=%s): %s", tokenId, taskID, err.Error()))
		return ""
	}
	return token.Key
}

// taskIsSubscription 判断任务是否通过订阅计费。
func taskIsSubscription(task *model.Task) bool {
	return task.PrivateData.BillingSource == BillingSourceSubscription && task.PrivateData.SubscriptionId > 0
}

// taskAdjustFunding 调整任务的资金来源（钱包或订阅），delta > 0 表示扣费，delta < 0 表示退还。
func taskAdjustFunding(task *model.Task, delta int) error {
	if taskIsSubscription(task) {
		return model.PostConsumeUserSubscriptionDelta(task.PrivateData.SubscriptionId, int64(delta))
	}
	if delta > 0 {
		return model.DecreaseUserQuota(task.UserId, delta, false)
	}
	return model.IncreaseUserQuota(task.UserId, -delta, false)
}

// taskAdjustTokenQuota 调整任务的令牌额度，delta > 0 表示扣费，delta < 0 表示退还。
// 需要通过 resolveTokenKey 运行时获取 key（不从 PrivateData 中读取）。
func taskAdjustTokenQuota(ctx context.Context, task *model.Task, delta int) {
	if task.PrivateData.TokenId <= 0 || delta == 0 {
		return
	}
	tokenKey := resolveTokenKey(ctx, task.PrivateData.TokenId, task.TaskID)
	if tokenKey == "" {
		return
	}
	var err error
	if delta > 0 {
		err = model.DecreaseTokenQuota(task.PrivateData.TokenId, tokenKey, delta)
	} else {
		err = model.IncreaseTokenQuota(task.PrivateData.TokenId, tokenKey, -delta)
	}
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("调整令牌额度失败 (delta=%d, task=%s): %s", delta, task.TaskID, err.Error()))
	}
}

// taskBillingOther 从 task 的 BillingContext 构建日志 Other 字段。
func taskBillingOther(task *model.Task) map[string]interface{} {
	other := make(map[string]interface{})
	if bc := task.PrivateData.BillingContext; bc != nil {
		other["model_price"] = bc.ModelPrice
		if bc.ModelRatio > 0 {
			other["model_ratio"] = bc.ModelRatio
		}
		other["group_ratio"] = bc.GroupRatio
		if bc.PriceVersionId > 0 {
			other["price_version_id"] = bc.PriceVersionId
		}
		if priceData := taskBillingContextPriceData(bc); priceData != nil {
			for k, v := range priceData.OtherRatios() {
				other[k] = v
			}
		}
		// 视频 token 计费的规格与冻结单价（OtherRatios 为空，不会与档位字段冲突）。
		if bc.BillingMode != "" {
			other["billing_mode"] = bc.BillingMode
		}
		if bc.AliasName != "" {
			other["alias_name"] = bc.AliasName
		}
		if bc.Resolution != "" {
			other["resolution"] = bc.Resolution
		}
		if bc.TokenPrice > 0 {
			other["token_price"] = bc.TokenPrice
		}
		if bc.EstimatedTokens > 0 {
			other["video_tokens"] = bc.EstimatedTokens
		}
		if bc.HasReferenceVideo {
			other["has_reference_video"] = true
		}
	}
	props := task.Properties
	if props.UpstreamModelName != "" && props.UpstreamModelName != props.OriginModelName {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = props.UpstreamModelName
	}
	return other
}

func taskBillingContextPriceData(bc *model.TaskBillingContext) *types.PriceData {
	if bc == nil || len(bc.OtherRatios) == 0 {
		return nil
	}
	priceData := &types.PriceData{}
	if !priceData.ReplaceOtherRatios(bc.OtherRatios) {
		return nil
	}
	return priceData
}

// taskModelName 从 BillingContext 或 Properties 中获取模型名称。
func taskModelName(task *model.Task) string {
	if bc := task.PrivateData.BillingContext; bc != nil && bc.OriginModelName != "" {
		return bc.OriginModelName
	}
	return task.Properties.OriginModelName
}

// taskPrivateRequestID returns the submission request id recorded on the task,
// used to key voucher refunds.
func taskPrivateRequestID(task *model.Task) string {
	if task == nil {
		return ""
	}
	return task.PrivateData.RequestId
}

// taskVoucherShare returns the voucher quota the submission consumed.
func taskVoucherShare(task *model.Task) int {
	if task == nil {
		return 0
	}
	share := task.PrivateData.VoucherQuota
	if share < 0 {
		return 0
	}
	if share > task.Quota {
		return task.Quota
	}
	return share
}

// taskVoucherCompanyId returns the enterprise whose voucher pool funded this
// task. It is reconstructed from the task's project token so the polling stage
// does not need the original request context.
func taskVoucherCompanyId(task *model.Task) int {
	if task == nil || task.PrivateData.VoucherQuota <= 0 {
		return 0
	}
	policy, err := model.LoadBusinessProjectRuntimePolicyForToken(task.PrivateData.TokenId, task.UserId)
	if err != nil || policy == nil {
		return 0
	}
	return policy.CompanyId
}

// RefundTaskQuota 统一的任务失败退款逻辑。
// 当异步任务失败时，退还资金与令牌额度，并回减用户和渠道用量。
// 返回资金来源是否已成功退还；失败时保留 quota，供显式重试或人工对账。
func RefundTaskQuota(ctx context.Context, task *model.Task, reason string) bool {
	quota := task.Quota
	if quota == 0 {
		return true
	}

	// 0. 退还优惠券占用（幂等，按请求 ID）。任务退款是全额的，所以券也全退。
	voucherRefundRequestID := taskPrivateRequestID(task)
	if err := model.RefundVoucher(voucherRefundRequestID); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("退还优惠券占用失败 task %s: %s", task.TaskID, err.Error()))
	}
	voucherShare := taskVoucherShare(task)

	// 1. 退还资金来源（钱包或订阅）
	if err := taskAdjustFunding(task, -quota); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("退还资金来源失败 task %s: %s", task.TaskID, err.Error()))
		return false
	}

	// 2. 退还令牌额度
	taskAdjustTokenQuota(ctx, task, -quota)

	// 3. 回减预扣时累计的用户和渠道用量，请求次数保持不变
	model.UpdateUserUsedQuota(task.UserId, -(quota - voucherShare))
	model.UpdateChannelUsedQuota(task.ChannelId, -(quota - voucherShare))
	model.UpdateUserVoucherUsedQuota(task.UserId, -voucherShare)
	// The original task submission creates one positive project-consumption
	// projection. A failed task must append the matching negative projection
	// after its funding refund succeeds, otherwise the project budget remains
	// permanently occupied even though the customer has been refunded. The ID is
	// stable across polling retries, so this append-only adjustment is idempotent.
	if task.PrivateData.TokenId > 0 {
		adjustmentRequestID := "task-refund-" + common.Sha1([]byte(fmt.Sprintf("%d:%s", task.ID, task.TaskID)))
		if err := model.RecordBusinessConsumptionAdjustment(model.RecordBusinessConsumptionAdjustmentParams{
			RequestId:    adjustmentRequestID,
			UserId:       task.UserId,
			TokenId:      task.PrivateData.TokenId,
			Quota:        -quota,
			VoucherQuota: -voucherShare,
			ChannelId:    task.ChannelId,
			ModelName:    taskModelName(task),
		}); err != nil {
			logger.LogError(ctx, fmt.Sprintf("task refund project consumption adjustment failed task %s: %s", task.TaskID, err.Error()))
		}
	}

	// 4. 记录日志
	other := taskBillingOther(task)
	other["task_id"] = task.TaskID
	other["reason"] = reason
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   model.LogTypeRefund,
		Content:   "",
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     quota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
	})

	// 5. 资金退款完成后再清除持久化标记。
	// 回写失败必须显式告警，避免漏掉潜在的重复退款风险。
	task.Quota = 0
	if err := task.UpdateQuota(); err != nil {
		logger.LogError(ctx, fmt.Sprintf("退款成功但清除 task quota 失败 task %s: %s", task.TaskID, err.Error()))
	}
	return true
}

// RecalculateTaskQuota 通用的异步差额结算。
// actualQuota 是任务完成后的实际应扣额度，与预扣额度 (task.Quota) 做差额结算。
// reason 用于日志记录（例如 "token重算" 或 "adaptor调整"）。
// clamps 可选：若计算 actualQuota 时发生额度饱和，将其记入日志 admin_info（仅管理员可见）。
func RecalculateTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason string, clamps ...*common.QuotaClamp) {
	if actualQuota <= 0 {
		return
	}
	preConsumedQuota := task.Quota
	quotaDelta := actualQuota - preConsumedQuota

	if quotaDelta == 0 {
		logger.LogInfo(ctx, fmt.Sprintf("任务 %s 预扣费准确（%s，%s）",
			task.TaskID, logger.LogQuota(actualQuota), reason))
		return
	}

	logger.LogInfo(ctx, fmt.Sprintf("任务 %s 差额结算：delta=%s（实际：%s，预扣：%s，%s）",
		task.TaskID,
		logger.LogQuota(quotaDelta),
		logger.LogQuota(actualQuota),
		logger.LogQuota(preConsumedQuota),
		reason,
	))

	// 调整资金来源
	if err := taskAdjustFunding(task, quotaDelta); err != nil {
		logger.LogError(ctx, fmt.Sprintf("差额结算资金调整失败 task %s: %s", task.TaskID, err.Error()))
		return
	}

	// 调整令牌额度
	taskAdjustTokenQuota(ctx, task, quotaDelta)

	// 差额结算会改变实际用量，因此券抵扣额也要重新结算；cashDelta 才是现金口径。
	voucherShareBefore := taskVoucherShare(task)
	voucherShareAfter := voucherShareBefore
	if requestID := taskPrivateRequestID(task); requestID != "" {
		if settled, err := model.SettleVoucher(task.UserId, taskVoucherCompanyId(task), requestID, actualQuota); err != nil {
			logger.LogWarn(ctx, fmt.Sprintf("任务差额结算券重算失败 task %s: %s", task.TaskID, err.Error()))
		} else if settled >= 0 {
			voucherShareAfter = settled
		}
	}
	cashDelta := quotaDelta - (voucherShareAfter - voucherShareBefore)

	if task.PrivateData.TokenId > 0 {
		// This adjustment is discovered only after an async upstream task has
		// completed, so its positive side cannot be a normal preflight budget
		// reservation. A stable ID includes both before/after values so multiple
		// distinct reconciliations remain append-only instead of suppressing one
		// another. Negative deltas are recorded too, preserving project budget
		// accuracy for refunds without allowing a negative net usage bypass.
		adjustmentRequestID := "task-adjust-" + common.Sha1([]byte(fmt.Sprintf("%d:%s:%d:%d", task.ID, task.TaskID, preConsumedQuota, actualQuota)))
		if err := model.RecordBusinessConsumptionAdjustment(model.RecordBusinessConsumptionAdjustmentParams{
			RequestId:    adjustmentRequestID,
			UserId:       task.UserId,
			TokenId:      task.PrivateData.TokenId,
			Quota:        quotaDelta,
			VoucherQuota: voucherShareAfter - voucherShareBefore,
			ChannelId:    task.ChannelId,
			ModelName:    taskModelName(task),
		}); err != nil {
			logger.LogError(ctx, fmt.Sprintf("task project budget reconciliation required task %s: %s", task.TaskID, err.Error()))
		}
	}

	task.Quota = actualQuota
	task.PrivateData.VoucherQuota = voucherShareAfter
	if err := task.UpdateQuota(); err != nil {
		logger.LogError(ctx, fmt.Sprintf("差额结算回写 quota 失败 task %s: %s", task.TaskID, err.Error()))
	}

	// 提交阶段已经累计过一次请求；结算阶段只调整最终用量（现金口径）。
	model.UpdateUserUsedQuota(task.UserId, cashDelta)
	model.UpdateChannelUsedQuota(task.ChannelId, cashDelta)
	model.UpdateUserVoucherUsedQuota(task.UserId, voucherShareAfter-voucherShareBefore)

	var logType int
	var logQuota int
	if quotaDelta > 0 {
		logType = model.LogTypeConsume
		logQuota = quotaDelta
	} else {
		logType = model.LogTypeRefund
		logQuota = -quotaDelta
	}
	other := taskBillingOther(task)
	other["task_id"] = task.TaskID
	other["pre_consumed_quota"] = preConsumedQuota
	other["actual_quota"] = actualQuota
	for _, clamp := range clamps {
		attachQuotaSaturationToOther(other, clamp)
	}
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:    task.UserId,
		LogType:   logType,
		Content:   reason,
		ChannelId: task.ChannelId,
		ModelName: taskModelName(task),
		Quota:     logQuota,
		TokenId:   task.PrivateData.TokenId,
		Group:     task.Group,
		Other:     other,
		NodeName:  task.PrivateData.NodeName,
	})
}

// RecalculateTaskQuotaByTokens 根据实际 token 消耗重新计费（异步差额结算）。
// 当任务成功且返回了 totalTokens 时，根据模型倍率和分组倍率重新计算实际扣费额度，
// 与预扣费的差额进行补扣或退还。支持钱包和订阅计费来源。
func RecalculateTaskQuotaByTokens(ctx context.Context, task *model.Task, totalTokens int) {
	if totalTokens <= 0 {
		return
	}

	modelName := taskModelName(task)

	// 获取模型价格和倍率
	modelRatio, hasRatioSetting, _ := ratio_setting.GetModelRatio(modelName)
	// 只有配置了倍率(非固定价格)时才按 token 重新计费
	if !hasRatioSetting || modelRatio <= 0 {
		return
	}

	// 获取用户和组的倍率信息
	group := task.Group
	if group == "" {
		user, err := model.GetUserById(task.UserId, false)
		if err == nil {
			group = user.Group
		}
	}
	if group == "" {
		return
	}

	groupRatio := ratio_setting.GetGroupRatio(group)
	userGroupRatio, hasUserGroupRatio := ratio_setting.GetGroupGroupRatio(group, group)

	var finalGroupRatio float64
	// 用户级模型倍率覆盖优先级最高（语义 A：替换组倍率），与 HandleGroupRatio 一致。
	if userModelRatio, ok := ratio_setting.GetUserModelRatio(task.UserId, modelName); ok {
		finalGroupRatio = userModelRatio
	} else if hasUserGroupRatio {
		finalGroupRatio = userGroupRatio
	} else {
		finalGroupRatio = groupRatio
	}

	// 计算结算倍率乘积（分辨率、视频输入折扣等单价修正）。
	// 时长倍率不参与结算：按 token 计费的上游返回的 token 数本身随时长增长
	//（视频 token ∝ 秒数），提交阶段的 seconds 只用于估算预扣，
	// 结算再乘一次会让费用随时长平方增长。
	otherMultiplier := 1.0
	if priceData := taskBillingContextPriceData(task.PrivateData.BillingContext); priceData != nil {
		otherMultiplier = priceData.OtherRatioMultiplierExcept(relaycommon.OtherRatioSeconds)
	}

	// 计算实际应扣费额度: totalTokens * modelRatio * groupRatio * otherMultiplier（饱和转换，防止溢出成负数）
	actualQuota, clamp := common.QuotaFromFloatChecked(float64(totalTokens) * modelRatio * finalGroupRatio * otherMultiplier)

	reason := fmt.Sprintf("token重算：tokens=%d, modelRatio=%.2f, groupRatio=%.2f, otherMultiplier=%.4f（不含时长倍率）", totalTokens, modelRatio, finalGroupRatio, otherMultiplier)
	RecalculateTaskQuota(ctx, task, actualQuota, reason, clamp)
}

// RecalculateTaskQuotaByVideoTokens 按视频 token 实际用量重算任务额度（异步差额结算）。
//
// 结算 token 优先取上游返回的 total_tokens；上游未返回时退回提交时的估算值，
// 此时额度与预扣一致、不产生差额。单价与分组倍率都使用提交时冻结的值，
// 保证改价或改分组不影响在途任务。
func RecalculateTaskQuotaByVideoTokens(ctx context.Context, task *model.Task, totalTokens int) {
	bc := task.PrivateData.BillingContext
	if bc == nil || bc.BillingMode != billing_setting.BillingModeVideoToken {
		return
	}

	tokenSource := "upstream"
	tokens := int64(totalTokens)
	if tokens <= 0 {
		tokenSource = "estimate"
		tokens = bc.EstimatedTokens
	}
	if tokens <= 0 || bc.TokenPrice <= 0 {
		logger.LogWarn(ctx, fmt.Sprintf("任务 %s 视频 token 结算缺少 token 数或单价，保持预扣额度", task.TaskID))
		return
	}

	// 金额 = token 数 / 100 万 × 单价（美元/百万 token），再按 QuotaPerUnit 换算成额度。
	actualQuota, clamp := common.QuotaRoundChecked(float64(tokens) / 1_000_000 * bc.TokenPrice * common.QuotaPerUnit * bc.GroupRatio)
	if actualQuota <= 0 {
		logger.LogWarn(ctx, fmt.Sprintf("任务 %s 视频 token 结算额度为 0，保持预扣额度", task.TaskID))
		return
	}

	reason := fmt.Sprintf("视频token结算：tokens=%d(%s), tokenPrice=%.6f/M, resolution=%s, groupRatio=%.2f", tokens, tokenSource, bc.TokenPrice, bc.Resolution, bc.GroupRatio)
	RecalculateTaskQuota(ctx, task, actualQuota, reason, clamp)
}
