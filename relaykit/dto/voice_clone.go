package dto

import (
	"encoding/json"
	"net/http"

	"github.com/QuantumNous/new-api/relaykit/types"
)

// VoiceCloneRequest 是 MiniMax 音色复刻（TokenHub sync_clone）请求。
//
// 该接口不是 OpenAI 标准端点：它返回 voice_id 与可选试听音频，
// 因此单独定义 DTO，不复用 AudioRequest（后者是 TTS/STT 的强类型结构）。
// 字段含义见 docs/website/MiniMax 音色复刻.md。
//
// 实现 relaykit/dto.Request 接口，使其复用主 Relay 流程的鉴权、限流、
// 预扣费与日志，而不必另建一套计费链路。
type VoiceCloneRequest struct {
	// Model 固定为 minimax-voice-clone。
	Model string `json:"model"`
	// AudioURL / AudioData / FileID 三选一。
	AudioURL  string `json:"audio_url,omitempty"`
	AudioData string `json:"audio_data,omitempty"`
	FileID    *int64 `json:"file_id,omitempty"`
	// TTSModel 是试听用的语音合成模型。
	TTSModel string `json:"tts_model,omitempty"`
	// VoiceID 自定义音色 id，不传则由上游生成。
	VoiceID string `json:"voice_id,omitempty"`
	// Text 为复刻试听文本，提供后按 T2A 标准计费。
	Text string `json:"text,omitempty"`
	// TextValidation 是音频样本的预期文本，用于 ASR 相似度校验。
	TextValidation string `json:"text_validation,omitempty"`
	// Accuracy 是 ASR 相似度阈值，默认 0.7。
	Accuracy *float64 `json:"accuracy,omitempty"`
	// OutputFormat 为 hex（默认）或 url；url 有效期 24h。
	OutputFormat string `json:"output_format,omitempty"`

	// Extra 保留上游未来新增字段，避免每加一个参数就改结构。
	Extra map[string]json.RawMessage `json:"-"`
}

// GetTokenCountMeta 返回计费用的 token 元信息。
//
// 音色复刻的用量由上游返回（usage.total_token），请求阶段无法得知，
// 因此这里只声明 tokenizer 类型，预扣费依赖模型单价配置。
func (r *VoiceCloneRequest) GetTokenCountMeta() *types.TokenCountMeta {
	meta := &types.TokenCountMeta{TokenType: types.TokenTypeTokenizer}
	if r != nil && r.Text != "" {
		meta.CombineText = r.Text
	}
	return meta
}

func (r *VoiceCloneRequest) IsStream(*http.Request) bool { return false }

func (r *VoiceCloneRequest) SetModelName(modelName string) {
	if r == nil {
		return
	}
	r.Model = modelName
}

// 编译期断言：VoiceCloneRequest 必须实现 Request 接口，
// 否则无法进入主 Relay 流程。
var _ Request = (*VoiceCloneRequest)(nil)
