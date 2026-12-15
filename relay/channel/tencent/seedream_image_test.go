package tencent

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedreamInfo(model string) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		OriginModelName: model,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelBaseUrl:    tokenHubBaseURL,
			UpstreamModelName: model,
		},
		RelayMode: relayconstant.RelayModeImagesGenerations,
	}
}

// 模型判定必须只命中 seedream-image-* 前缀，
// 不能误伤火山直连的 seedream-4-0-*（后者走 volcengine 渠道）。
func TestIsSeedreamImageModel(t *testing.T) {
	for _, model := range []string{
		"seedream-image-v5.5",
		"seedream-image-v5.0-pro",
		"seedream-image-v5.0-lite",
		"seedream-image-v5.0-flash",
	} {
		assert.True(t, IsSeedreamImageModel(model), model)
	}

	for _, model := range []string{
		"seedream-4-0-250828",
		"doubao-seedream-4-0-250828",
		"gpt-image-1",
		"",
	} {
		assert.False(t, IsSeedreamImageModel(model), model)
	}
}

// 上游不支持 n>1（组图由 sequential_image_generation_options 控制），
// 直接拒绝避免「请求 n=1 实际返回多张」的计费争议。
func TestSeedreamRejectsMultipleN(t *testing.T) {
	n := uint(2)
	_, err := (&SeedreamImageAdaptor{}).ConvertImageRequest(nil, seedreamInfo("seedream-image-v5.5"), dto.ImageRequest{
		Prompt: "a cat",
		N:      &n,
	})
	assert.Error(t, err)
}

// 文生图：不传 images 时不得把空数组发给上游。
func TestSeedreamConvertTextToImage(t *testing.T) {
	payload, err := (&SeedreamImageAdaptor{}).ConvertImageRequest(nil, seedreamInfo("seedream-image-v5.5"), dto.ImageRequest{
		Prompt: "a cat",
		Size:   "2048x2048",
	})
	require.NoError(t, err)

	m, ok := payload.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "seedream-image-v5.5", m["model"])
	assert.Equal(t, "a cat", m["prompt"])
	assert.Equal(t, "2048x2048", m["size"])
	assert.NotContains(t, m, "images")
}

// 参考生图：images 必须原样透传，这是参考生图与文生图的唯一区别。
func TestSeedreamConvertReferenceImage(t *testing.T) {
	payload, err := (&SeedreamImageAdaptor{}).ConvertImageRequest(nil, seedreamInfo("seedream-image-v5.0-pro"), dto.ImageRequest{
		Prompt: "a cat",
		Images: json.RawMessage(`["https://example.com/ref.jpg"]`),
	})
	require.NoError(t, err)

	m := payload.(map[string]any)
	assert.JSONEq(t, `["https://example.com/ref.jpg"]`, string(m["images"].(json.RawMessage)))
}

// size 档位写法需要归一化（大小写/空格），像素值原样保留。
func TestNormalizeSeedreamSize(t *testing.T) {
	cases := map[string]string{
		"1K":        "1k",
		"2k":        "2k",
		"1.5K":      "1.5k",
		" 4K ":      "4k",
		"auto":      "auto",
		"2048x2048": "2048x2048",
		"1024x768":  "1024x1024", // 未匹配档位时原样返回（此断言在下方单独校验）
	}
	for input, want := range cases {
		got := normalizeSeedreamSize(input)
		if input == "1024x768" {
			assert.Equal(t, input, got, "pixel size must be preserved verbatim")
			continue
		}
		assert.Equal(t, want, got, "input=%q", input)
	}
}

// 上游专有参数（图层拆分、组图、提示词优化）由调用方透传，不得丢失。
func TestSeedreamForwardsExtraFields(t *testing.T) {
	payload, err := (&SeedreamImageAdaptor{}).ConvertImageRequest(nil, seedreamInfo("seedream-image-v5.0-lite"), dto.ImageRequest{
		Prompt: "a cat",
		Extra: map[string]json.RawMessage{
			"layer_decomposition":                 json.RawMessage(`true`),
			"sequential_image_generation":         json.RawMessage(`"auto"`),
			"sequential_image_generation_options": json.RawMessage(`{"max_images":3}`),
			"optimize_prompt_options":             json.RawMessage(`{"mode":"standard"}`),
		},
	})
	require.NoError(t, err)

	m := payload.(map[string]any)
	assert.Contains(t, m, "layer_decomposition")
	assert.Contains(t, m, "sequential_image_generation")
	assert.Contains(t, m, "sequential_image_generation_options")
	assert.Contains(t, m, "optimize_prompt_options")
}

// extra 中与显式映射同名的键不得覆盖已构造的值。
func TestSeedreamExtraDoesNotOverrideExplicitFields(t *testing.T) {
	payload, err := (&SeedreamImageAdaptor{}).ConvertImageRequest(nil, seedreamInfo("seedream-image-v5.5"), dto.ImageRequest{
		Prompt: "canonical",
		Extra:  map[string]json.RawMessage{"prompt": json.RawMessage(`"hijacked"`)},
	})
	require.NoError(t, err)

	m := payload.(map[string]any)
	assert.Equal(t, "canonical", m["prompt"])
}

// 计费依据是 tokenhub_usage.total_tokens；缺失时总量为 0。
func TestSeedreamUsageBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name      string
		body      string
		wantTotal int
	}{
		{
			name:      "with tokenhub_usage",
			body:      `{"created":1,"data":[{"url":"https://x/a.jpg"}],"tokenhub_usage":{"total_tokens":60000}}`,
			wantTotal: 60000,
		},
		{
			name:      "without tokenhub_usage",
			body:      `{"created":1,"data":[{"url":"https://x/a.jpg"}]}`,
			wantTotal: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			info := seedreamInfo("seedream-image-v5.5")

			resp := &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(tc.body)),
			}
			_, apiErr := (&SeedreamImageAdaptor{}).DoResponse(c, resp, info)
			require.Nil(t, apiErr)
			assert.Equal(t, http.StatusOK, w.Code)

			out := w.Body.String()
			assert.Contains(t, out, `"total_tokens":`+itoa(tc.wantTotal))
			assert.Contains(t, out, "https://x/a.jpg")
		})
	}
}

// 上游返回空 data 必须报错，避免客户端拿到空结果却已扣费。
func TestSeedreamRejectsEmptyData(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"created":1,"data":[]}`)),
	}
	_, apiErr := (&SeedreamImageAdaptor{}).DoResponse(c, resp, seedreamInfo("seedream-image-v5.5"))
	assert.NotNil(t, apiErr)
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	digits := ""
	for v > 0 {
		digits = string(rune('0'+v%10)) + digits
		v /= 10
	}
	return digits
}
