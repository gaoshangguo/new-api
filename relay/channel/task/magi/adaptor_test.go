package magi

import (
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func withMetadata(m map[string]interface{}) *relaycommon.TaskSubmitReq {
	return &relaycommon.TaskSubmitReq{Model: "magi-2", Prompt: "a cat", Metadata: m}
}

// 纯文本请求：补默认 ratio，resolution 固定 1080p。
func TestConvertToRequestPayloadTextOnly(t *testing.T) {
	req := &relaycommon.TaskSubmitReq{Model: "magi-2", Prompt: "a cat", Duration: 5}

	payload, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	require.NoError(t, err)
	assert.Equal(t, "magi-2", payload.Model)
	require.Len(t, payload.Content, 1)
	assert.Equal(t, "text", payload.Content[0].Type)
	assert.Equal(t, "a cat", payload.Content[0].Text)
	assert.Equal(t, 5, int(*payload.Duration))
	assert.Equal(t, "16:9", payload.Ratio)
	assert.Equal(t, resolution1080p, payload.Resolution)
}

// 参考视频必须原样转发，这是参考视频差异计费的前提。
func TestConvertToRequestPayloadForwardsReferenceVideo(t *testing.T) {
	req := withMetadata(map[string]interface{}{
		"duration": 5,
		"ratio":    "9:16",
		"content": []interface{}{
			map[string]interface{}{"type": "text", "text": "a cat"},
			map[string]interface{}{
				"type":      "video_url",
				"role":      "reference_video",
				"video_url": map[string]interface{}{"url": "https://example.com/ref.mp4"},
			},
		},
	})

	payload, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	require.NoError(t, err)
	require.Len(t, payload.Content, 2)
	assert.Equal(t, "reference_video", payload.Content[1].Role)
	require.NotNil(t, payload.Content[1].VideoURL)
	assert.Equal(t, "https://example.com/ref.mp4", payload.Content[1].VideoURL.URL)
	assert.Equal(t, "9:16", payload.Ratio)
}

// 通用 images 字段必须标注为普通参考图，否则上游不会按参考图处理。
func TestConvertToRequestPayloadImagesBecomeReferenceImages(t *testing.T) {
	req := &relaycommon.TaskSubmitReq{
		Model:    "magi-2",
		Prompt:   "a cat",
		Duration: 5,
		Images:   []string{"https://example.com/a.png"},
	}

	payload, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	require.NoError(t, err)

	var imageItem *ContentItem
	for i := range payload.Content {
		if payload.Content[i].Type == "image_url" {
			imageItem = &payload.Content[i]
		}
	}
	require.NotNil(t, imageItem)
	assert.Equal(t, "reference_image", imageItem.Role)
	require.NotNil(t, imageItem.ImageURL)
	assert.Equal(t, "https://example.com/a.png", imageItem.ImageURL.URL)
}

// 时长超出上游 4~30 秒必须拒绝：它既是上游硬约束，也是计费乘数。
func TestConvertToRequestPayloadRejectsDurationOutOfRange(t *testing.T) {
	for _, seconds := range []int{3, 31, -1} {
		req := &relaycommon.TaskSubmitReq{Model: "magi-2", Prompt: "a cat", Duration: seconds}
		_, err := (&TaskAdaptor{}).convertToRequestPayload(req)
		assert.Error(t, err, "duration=%d should be rejected", seconds)
	}

	for _, seconds := range []int{4, 30} {
		req := &relaycommon.TaskSubmitReq{Model: "magi-2", Prompt: "a cat", Duration: seconds}
		_, err := (&TaskAdaptor{}).convertToRequestPayload(req)
		assert.NoError(t, err, "duration=%d should be accepted", seconds)
	}
}

// 不支持的比例必须拒绝；size 可推导出标准比例。
func TestConvertToRequestPayloadRatio(t *testing.T) {
	req := withMetadata(map[string]interface{}{"duration": 5, "ratio": "5:4"})
	_, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	assert.Error(t, err)

	req = &relaycommon.TaskSubmitReq{Model: "magi-2", Prompt: "a cat", Duration: 5, Size: "1920x1080"}
	payload, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	require.NoError(t, err)
	assert.Equal(t, "16:9", payload.Ratio)
}

// 上游只支持 1080p，其他分辨率必须拒绝。
func TestConvertToRequestPayloadRejectsNon1080pResolution(t *testing.T) {
	req := withMetadata(map[string]interface{}{"duration": 5, "resolution": "720p"})
	_, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	assert.Error(t, err)

	req = withMetadata(map[string]interface{}{"duration": 5, "resolution": "1080p"})
	_, err = (&TaskAdaptor{}).convertToRequestPayload(req)
	assert.NoError(t, err)
}

// 首尾帧模式不能混入普通参考媒体。
func TestConvertToRequestPayloadRejectsMixedFrameAndReference(t *testing.T) {
	req := withMetadata(map[string]interface{}{
		"duration": 5,
		"content": []interface{}{
			map[string]interface{}{"type": "text", "text": "a cat"},
			map[string]interface{}{"type": "image_url", "role": "first_frame", "image_url": map[string]interface{}{"url": "https://example.com/f.png"}},
			map[string]interface{}{"type": "video_url", "role": "reference_video", "video_url": map[string]interface{}{"url": "https://example.com/r.mp4"}},
		},
	})

	_, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	assert.Error(t, err)
}

// 缺少角色的媒体项必须拒绝，避免上游行为歧义。
func TestConvertToRequestPayloadRejectsMediaWithoutRole(t *testing.T) {
	req := withMetadata(map[string]interface{}{
		"duration": 5,
		"content": []interface{}{
			map[string]interface{}{"type": "text", "text": "a cat"},
			map[string]interface{}{"type": "image_url", "image_url": map[string]interface{}{"url": "https://example.com/a.png"}},
		},
	})

	_, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	assert.Error(t, err)
}

// 未知 content 类型必须拒绝。
func TestConvertToRequestPayloadRejectsUnknownContentType(t *testing.T) {
	req := withMetadata(map[string]interface{}{
		"duration": 5,
		"content":  []interface{}{map[string]interface{}{"type": "file_url"}},
	})

	_, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	assert.Error(t, err)
}

// 状态映射：expired / cancelled 必须落到失败，否则任务会永久轮询且不退款。
func TestParseTaskResultStatusMapping(t *testing.T) {
	tests := []struct {
		status string
		want   string
	}{
		{"queued", "QUEUED"},
		{"running", "IN_PROGRESS"},
		{"succeeded", "SUCCESS"},
		{"failed", "FAILURE"},
		{"expired", "FAILURE"},
		{"cancelled", "FAILURE"},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			info, err := (&TaskAdaptor{}).ParseTaskResult([]byte(`{"id":"t1","status":"` + tt.status + `"}`))
			require.NoError(t, err)
			assert.Equal(t, tt.want, info.Status)
		})
	}
}

// 成功时必须带回视频链接，供落库与代理使用。
func TestParseTaskResultCarriesVideoURL(t *testing.T) {
	info, err := (&TaskAdaptor{}).ParseTaskResult([]byte(`{
		"id":"t1","status":"succeeded",
		"content":{"video_url":"https://example.com/out.mp4"}
	}`))
	require.NoError(t, err)
	assert.Equal(t, "SUCCESS", info.Status)
	assert.Equal(t, "https://example.com/out.mp4", info.Url)
}

// 上游 error 为空时，失败原因要回落到状态名，便于排查。
func TestParseTaskResultFallbackReason(t *testing.T) {
	info, err := (&TaskAdaptor{}).ParseTaskResult([]byte(`{"id":"t1","status":"expired"}`))
	require.NoError(t, err)
	assert.Equal(t, "expired", info.Reason)

	info, err = (&TaskAdaptor{}).ParseTaskResult([]byte(`{"id":"t1","status":"cancelled"}`))
	require.NoError(t, err)
	assert.Equal(t, "task cancelled", info.Reason)
}

// 参考视频能力必须声明，否则参考视频请求会按普通价格少收。
func TestTaskAdaptorSupportsReferenceVideoInput(t *testing.T) {
	assert.True(t, (&TaskAdaptor{}).SupportsReferenceVideoInput())
}

// Base URL 缺失时必须报错，不能发出无效请求。
func TestBuildRequestURLRequiresBaseURL(t *testing.T) {
	adaptor := &TaskAdaptor{}
	_, err := adaptor.BuildRequestURL(&relaycommon.RelayInfo{})
	assert.Error(t, err, "empty base URL must be rejected")

	adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://gateway.example/v2/llm/"}})
	url, err := adaptor.BuildRequestURL(&relaycommon.RelayInfo{})
	require.NoError(t, err)
	assert.Equal(t, "https://gateway.example/v2/llm/doubao/contents/generations/tasks", url)
}
