package tencent

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// TokenHub MiniMax 音色复刻端点。该接口是同步的：一次请求返回 voice_id
// 与可选试听音频，不是异步任务，也不是 OpenAI 音频流。
// 文档：docs/website/MiniMax 音色复刻.md
const voiceClonePath = "/v1/wand/minimax-tts/sync_clone"

// VoiceCloneModel 是上游固定的复刻模型名。
const VoiceCloneModel = "minimax-voice-clone"

// IsVoiceCloneModel 判断是否为音色复刻模型。
func IsVoiceCloneModel(model string) bool {
	return model == VoiceCloneModel
}

// VoiceCloneUpstreamResponse 是上游 sync_clone 响应。
// base_resp.status_code != 0 表示业务失败（HTTP 仍可能是 200）。
type VoiceCloneUpstreamResponse struct {
	VoiceID        string `json:"voice_id"`
	InputSensitive bool   `json:"input_sensitive"`
	DemoAudio      string `json:"demo_audio"`
	ExtraInfo      *struct {
		AudioLength     int64 `json:"audio_length"`
		AudioSampleRate int64 `json:"audio_sample_rate"`
		AudioSize       int64 `json:"audio_size"`
		Bitrate         int64 `json:"bitrate"`
		WordCount       int64 `json:"word_count"`
		UsageCharacters int64 `json:"usage_characters"`
	} `json:"extra_info"`
	BaseResp struct {
		StatusCode int64  `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp"`
	Usage *struct {
		TotalToken int64 `json:"total_token"`
	} `json:"usage"`
}

// BuildVoiceCloneBody 组装上游请求体。
//
// 上游要求 audio_url / audio_data / file_id 三选一，这里提前校验，
// 避免把必然失败的请求发到上游并消耗额度。
func BuildVoiceCloneBody(info *relaycommon.RelayInfo, request *dto.VoiceCloneRequest) (map[string]any, error) {
	if request == nil {
		return nil, fmt.Errorf("request is required")
	}
	hasAudio := strings.TrimSpace(request.AudioURL) != "" ||
		strings.TrimSpace(request.AudioData) != "" ||
		request.FileID != nil
	if !hasAudio {
		return nil, fmt.Errorf("one of audio_url, audio_data or file_id is required")
	}

	model := strings.TrimSpace(request.Model)
	if model == "" {
		model = VoiceCloneModel
	}
	// 渠道可能把模型映射成上游名，优先使用映射后的名称。
	if info != nil && strings.TrimSpace(info.UpstreamModelName) != "" {
		model = info.UpstreamModelName
	}

	payload := map[string]any{
		"model": model,
	}
	if request.AudioURL != "" {
		payload["audio_url"] = request.AudioURL
	}
	if request.AudioData != "" {
		payload["audio_data"] = request.AudioData
	}
	if request.FileID != nil {
		payload["file_id"] = *request.FileID
	}
	if request.TTSModel != "" {
		payload["tts_model"] = request.TTSModel
	}
	if request.VoiceID != "" {
		payload["voice_id"] = request.VoiceID
	}
	if request.Text != "" {
		payload["text"] = request.Text
	}
	if request.TextValidation != "" {
		payload["text_validation"] = request.TextValidation
	}
	if request.Accuracy != nil {
		payload["accuracy"] = *request.Accuracy
	}
	if request.OutputFormat != "" {
		payload["output_format"] = request.OutputFormat
	}

	// 上游未来新增字段由 Extra 透传，已显式映射的键不覆盖。
	for key, raw := range request.Extra {
		if len(raw) == 0 {
			continue
		}
		if _, exists := payload[key]; exists {
			continue
		}
		payload[key] = raw
	}
	return payload, nil
}

// VoiceCloneRequestURL 返回上游完整地址。
func VoiceCloneRequestURL(info *relaycommon.RelayInfo) (string, error) {
	if info == nil {
		return "", fmt.Errorf("relay info is required")
	}
	baseURL := strings.TrimRight(info.ChannelBaseUrl, "/")
	if baseURL == "" {
		baseURL = tokenHubBaseURL
	}
	return baseURL + voiceClonePath, nil
}

// VoiceCloneDoRequest 发送复刻请求。
func VoiceCloneDoRequest(c *gin.Context, info *relaycommon.RelayInfo, payload map[string]any) (*http.Response, *types.NewAPIError) {
	url, err := VoiceCloneRequestURL(info)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	body, err := common.Marshal(payload)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}

	client, err := service.GetHttpClientWithProxy(info.ChannelSetting.Proxy)
	if err != nil {
		return nil, types.NewOpenAIError(fmt.Errorf("new proxy http client failed: %w", err), types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}

	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+info.ApiKey)

	resp, err := client.Do(req)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}
	return resp, nil
}

// ParseVoiceCloneResponse 解析上游响应并返回计费用量。
//
// 计费口径按需求方确认：复刻请求本身按 usage.total_token 直接计费。
// 上游若未返回 usage，则回落到 extra_info.usage_characters（试听字数），
// 两者都缺失时用量为 0，由上层决定是否免费。
func ParseVoiceCloneResponse(respBody []byte) (*VoiceCloneUpstreamResponse, int64, error) {
	var parsed VoiceCloneUpstreamResponse
	if err := common.Unmarshal(respBody, &parsed); err != nil {
		return nil, 0, fmt.Errorf("unmarshal voice clone response failed: %w", err)
	}
	if parsed.BaseResp.StatusCode != 0 {
		return nil, 0, fmt.Errorf("voice clone failed: %d - %s", parsed.BaseResp.StatusCode, parsed.BaseResp.StatusMsg)
	}
	if strings.TrimSpace(parsed.VoiceID) == "" {
		return nil, 0, fmt.Errorf("voice clone response missing voice_id")
	}

	usageTokens := int64(0)
	if parsed.Usage != nil && parsed.Usage.TotalToken > 0 {
		usageTokens = parsed.Usage.TotalToken
	} else if parsed.ExtraInfo != nil && parsed.ExtraInfo.UsageCharacters > 0 {
		usageTokens = parsed.ExtraInfo.UsageCharacters
	}
	return &parsed, usageTokens, nil
}

// readAllAndClose 读取并关闭响应体，限制最大字节数防止异常上游耗尽内存。
func readAllAndClose(body io.ReadCloser) ([]byte, error) {
	defer body.Close()
	return io.ReadAll(io.LimitReader(body, 8<<20))
}
