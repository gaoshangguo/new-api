package relay

import (
	"fmt"
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel/tencent"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	relaydto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// VoiceCloneHelper 处理 MiniMax 音色复刻（TokenHub sync_clone）。
//
// 与 AudioHelper 的区别：上游返回的是 JSON（voice_id + 可选试听音频），
// 不是音频二进制流，因此不能走 ConvertAudioRequest / handleTTSResponse。
func VoiceCloneHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)

	request, ok := info.Request.(*relaydto.VoiceCloneRequest)
	if !ok {
		return types.NewError(fmt.Errorf("invalid request type for voice clone"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	// 模型映射：允许渠道把 minimax-voice-clone 映射为其他上游名。
	copied := *request
	if err := helper.ModelMappedHelper(c, info, &copied); err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}

	payload, err := tencent.BuildVoiceCloneBody(info, &copied)
	if err != nil {
		return types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	resp, apiErr := tencent.VoiceCloneDoRequest(c, info, payload)
	if apiErr != nil {
		return apiErr
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		newAPIError = service.RelayErrorHandler(c.Request.Context(), resp, false)
		service.ResetStatusCode(newAPIError, c.GetString("status_code_mapping"))
		return newAPIError
	}

	body, readErr := readVoiceCloneBody(resp)
	if readErr != nil {
		return types.NewOpenAIError(readErr, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}

	parsed, usageTokens, parseErr := tencent.ParseVoiceCloneResponse(body)
	if parseErr != nil {
		return types.NewOpenAIError(parseErr, types.ErrorCodeBadResponseBody, http.StatusBadGateway)
	}

	// 计费：按需求方确认，复刻请求本身按 usage.total_token 直接计费。
	//
	// 用量来源优先级：
	//  1. 上游 usage.total_token
	//  2. 上游 extra_info.usage_characters（试听字符数）
	//  3. 请求文本的本地估算 token 数
	// 三者都为 0 时（例如未传 text 且上游未返回 usage），回落到本次请求的
	// 预扣额度，保证「已发起复刻但拿不到用量」不会被静默免费。
	//
	// 注意：按倍率计费的路径以 PromptTokens 为基准（额度 = PromptTokens × 倍率），
	// 因此本地估算值必须让位给上游真实用量，否则会按请求文本的少量 token 计费，
	// 造成严重少收。
	billedTokens := int(usageTokens)
	if billedTokens <= 0 {
		billedTokens = info.GetEstimatePromptTokens()
	}
	if billedTokens <= 0 {
		billedTokens = info.FinalPreConsumedQuota
	}
	usage := &relaydto.Usage{
		PromptTokens:     billedTokens,
		CompletionTokens: 0,
		TotalTokens:      billedTokens,
	}
	service.PostTextConsumeQuota(c, info, usage, nil)

	logger.LogDebug(c, "voice clone succeeded: model=%s voice_id=%s tokens=%d", info.OriginModelName, parsed.VoiceID, usageTokens)

	c.JSON(http.StatusOK, gin.H{
		"voice_id":        parsed.VoiceID,
		"input_sensitive": parsed.InputSensitive,
		"demo_audio":      parsed.DemoAudio,
		"extra_info":      parsed.ExtraInfo,
		"usage":           parsed.Usage,
	})
	return nil
}

// readVoiceCloneBody 读取上游响应体并限制大小，避免异常上游耗尽内存。
func readVoiceCloneBody(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}
