package tencent

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func cloneInfo(model string) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		OriginModelName: model,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelBaseUrl:    tokenHubBaseURL,
			UpstreamModelName: model,
		},
	}
}

// 上游要求 audio_url / audio_data / file_id 三选一，缺失必须提前拒绝，
// 避免把必然失败的请求送到上游并消耗额度。
func TestBuildVoiceCloneBodyRequiresAudioSource(t *testing.T) {
	_, err := BuildVoiceCloneBody(cloneInfo(VoiceCloneModel), &dto.VoiceCloneRequest{
		Model: VoiceCloneModel,
	})
	assert.Error(t, err)

	for _, req := range []*dto.VoiceCloneRequest{
		{Model: VoiceCloneModel, AudioURL: "https://example.com/a.wav"},
		{Model: VoiceCloneModel, AudioData: "UklGRg=="},
		{Model: VoiceCloneModel, FileID: ptrInt64(42)},
	} {
		_, err := BuildVoiceCloneBody(cloneInfo(VoiceCloneModel), req)
		assert.NoError(t, err)
	}
}

// 模型名优先取渠道映射后的上游名，便于同一别名指向不同上游模型。
func TestBuildVoiceCloneBodyPrefersMappedModel(t *testing.T) {
	info := cloneInfo("minimax-voice-clone")
	info.UpstreamModelName = "upstream-clone"
	payload, err := BuildVoiceCloneBody(info, &dto.VoiceCloneRequest{
		Model:    "client-alias",
		AudioURL: "https://example.com/a.wav",
	})
	require.NoError(t, err)
	assert.Equal(t, "upstream-clone", payload["model"])
}

// 上游可选参数必须原样透传，不能丢字段。
func TestBuildVoiceCloneBodyForwardsOptionalFields(t *testing.T) {
	payload, err := BuildVoiceCloneBody(cloneInfo(VoiceCloneModel), &dto.VoiceCloneRequest{
		Model:          VoiceCloneModel,
		AudioURL:       "https://example.com/a.wav",
		TTSModel:       "minimax-speech-2.8-hd",
		VoiceID:        "my-voice-1",
		Text:           "hello",
		TextValidation: "hello",
		Accuracy:       ptrFloat64(0.9),
		OutputFormat:   "url",
	})
	require.NoError(t, err)
	assert.Equal(t, "minimax-speech-2.8-hd", payload["tts_model"])
	assert.Equal(t, "my-voice-1", payload["voice_id"])
	assert.Equal(t, "hello", payload["text"])
	assert.Equal(t, "hello", payload["text_validation"])
	assert.Equal(t, 0.9, payload["accuracy"])
	assert.Equal(t, "url", payload["output_format"])
}

// 计费口径：优先 usage.total_token，缺失时回落 extra_info.usage_characters。
func TestParseVoiceCloneResponseUsageFallback(t *testing.T) {
	withUsage := []byte(`{
		"voice_id":"MiniMax001-abc",
		"usage":{"total_token":1920},
		"base_resp":{"status_code":0,"status_msg":"success"}
	}`)
	parsed, tokens, err := ParseVoiceCloneResponse(withUsage)
	require.NoError(t, err)
	assert.Equal(t, "MiniMax001-abc", parsed.VoiceID)
	assert.Equal(t, int64(1920), tokens)

	withCharacters := []byte(`{
		"voice_id":"MiniMax001-abc",
		"extra_info":{"usage_characters":18},
		"base_resp":{"status_code":0,"status_msg":"success"}
	}`)
	_, tokens, err = ParseVoiceCloneResponse(withCharacters)
	require.NoError(t, err)
	assert.Equal(t, int64(18), tokens)

	noUsage := []byte(`{"voice_id":"v","base_resp":{"status_code":0,"status_msg":"success"}}`)
	_, tokens, err = ParseVoiceCloneResponse(noUsage)
	require.NoError(t, err)
	assert.Equal(t, int64(0), tokens)
}

// 上游业务错误（HTTP 200 但 status_code != 0）必须当失败处理。
func TestParseVoiceCloneResponseRejectsBusinessError(t *testing.T) {
	body := []byte(`{"voice_id":"","base_resp":{"status_code":1004,"status_msg":"invalid audio"}}`)
	_, _, err := ParseVoiceCloneResponse(body)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid audio")
}

// 缺少 voice_id 视为失败，避免返回空音色让客户端误以为成功。
func TestParseVoiceCloneResponseRequiresVoiceID(t *testing.T) {
	body := []byte(`{"base_resp":{"status_code":0,"status_msg":"success"}}`)
	_, _, err := ParseVoiceCloneResponse(body)
	assert.Error(t, err)
}

// 上游地址必须落在 sync_clone 端点，且默认使用 TokenHub 基址。
func TestVoiceCloneRequestURL(t *testing.T) {
	url, err := VoiceCloneRequestURL(cloneInfo(VoiceCloneModel))
	require.NoError(t, err)
	assert.Equal(t, tokenHubBaseURL+"/v1/wand/minimax-tts/sync_clone", url)

	// 渠道显式配置的基址优先。
	info := cloneInfo(VoiceCloneModel)
	info.ChannelBaseUrl = "https://custom.example"
	url, err = VoiceCloneRequestURL(info)
	require.NoError(t, err)
	assert.Equal(t, "https://custom.example/v1/wand/minimax-tts/sync_clone", url)
}

// 模型判定必须只命中 minimax-voice-clone，避免误分流其他模型。
func TestIsVoiceCloneModel(t *testing.T) {
	assert.True(t, IsVoiceCloneModel(VoiceCloneModel))
	assert.False(t, IsVoiceCloneModel("minimax-speech-2.8-hd"))
	assert.False(t, IsVoiceCloneModel("minimax-voice-clone-2"))
}

func ptrInt64(v int64) *int64       { return &v }
func ptrFloat64(v float64) *float64 { return &v }
