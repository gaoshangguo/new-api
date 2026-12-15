package tencent

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/gin-gonic/gin"
)

// TokenHub Seedream 生图为同步接口：一次请求直接返回图片 URL 或 base64，
// 无需轮询。与 WAND-Vega 的区别是不返回任务 ID，因此不能按任务计费。
// 文档：docs/website/腾讯云Seedream 生图调用指南.md
const seedreamImagePath = "/v1/wand/si-image/generation"

// seedreamSizeTiers 是上游支持的分辨率档位写法（与像素值二选一，不可混用）。
var seedreamSizeTiers = map[string]struct{}{
	"1k":   {},
	"1.5k": {},
	"2k":   {},
	"3k":   {},
	"4k":   {},
	"auto": {},
}

// IsSeedreamImageModel 判断是否为 TokenHub Seedream 生图模型。
// 注意与火山直连的 seedream-4-0-* 区分：后者走 volcengine 渠道，
// TokenHub 的模型名统一带 seedream-image- 前缀。
func IsSeedreamImageModel(model string) bool {
	return strings.HasPrefix(model, "seedream-image-")
}

// SeedreamImageAdaptor 把 OpenAI 风格 /v1/images/generations 请求转换为
// TokenHub Seedream 同步生图协议。
type SeedreamImageAdaptor struct {
	openai.Adaptor
}

func (a *SeedreamImageAdaptor) Init(info *relaycommon.RelayInfo) {
	a.Adaptor.Init(info)
}

func (a *SeedreamImageAdaptor) GetRequestURL(info *relaycommon.RelayInfo) (string, error) {
	return relaycommon.GetFullRequestURL(info.ChannelBaseUrl, seedreamImagePath, info.ChannelType), nil
}

// ConvertImageRequest 构造上游请求体。
//
// 上游字段与 OpenAI 生图基本一一对应，但有三处差异需要处理：
//   - size 支持档位（1K/2K）与像素值两种写法，直接透传由上游校验；
//   - 参考图走 images[]，OpenAI 请求里对应 images 字段；
//   - 组图与图层拆分等能力通过 extra 透传，不猜测取值。
func (a *SeedreamImageAdaptor) ConvertImageRequest(_ *gin.Context, info *relaycommon.RelayInfo, request dto.ImageRequest) (any, error) {
	if request.N != nil && *request.N > 1 {
		// 组图数量由 sequential_image_generation_options.max_images 控制，
		// n>1 会与上游语义冲突，直接拒绝避免计费口径歧义。
		return nil, fmt.Errorf("seedream image generation does not support n > 1; use sequential_image_generation_options instead")
	}

	payload := map[string]any{
		"model":  info.UpstreamModelName,
		"prompt": request.Prompt,
	}
	if size := strings.TrimSpace(request.Size); size != "" {
		payload["size"] = normalizeSeedreamSize(size)
	}
	if len(request.Images) > 0 && string(request.Images) != "null" {
		payload["images"] = request.Images
	}
	if request.Watermark != nil {
		payload["watermark"] = *request.Watermark
	}
	if request.ResponseFormat != "" {
		payload["response_format"] = request.ResponseFormat
	}

	// 其余上游专有参数（图层拆分、组图、提示词优化等）由调用方显式透传，
	// 不做默认注入，避免改变上游默认行为。
	for key, raw := range request.Extra {
		if len(raw) == 0 {
			continue
		}
		switch key {
		case "model", "prompt", "size", "images", "watermark", "response_format":
			// 已由上面的显式映射处理，避免重复或覆盖。
			continue
		}
		payload[key] = raw
	}

	return payload, nil
}

// normalizeSeedreamSize 把常见像素写法统一到上游档位。
// 上游同时接受档位与像素值，这里只在能明确归类时转换，
// 其余原样保留交上游判断，避免错误改写用户意图。
func normalizeSeedreamSize(size string) string {
	lower := strings.ToLower(strings.TrimSpace(size))
	if _, ok := seedreamSizeTiers[lower]; ok {
		return lower
	}
	// "2k"、"1.5K" 等带空格的写法归一化。
	if compact := strings.ReplaceAll(lower, " ", ""); compact != lower {
		if _, ok := seedreamSizeTiers[compact]; ok {
			return compact
		}
	}
	return size
}

func (a *SeedreamImageAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (any, error) {
	return channel.DoApiRequest(a, c, info, requestBody)
}

// DoResponse 解析同步生图响应并转换为 OpenAI 图片响应。
//
// 上游成功时返回 {created, data[], model, tokenhub_usage.total_tokens}，
// 计费口径是 tokenhub_usage.total_tokens；缺失时降级为 0 由上层决定是否计费。
func (a *SeedreamImageAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (any, *types.NewAPIError) {
	if info.RelayMode != relayconstant.RelayModeImagesGenerations {
		return a.Adaptor.DoResponse(c, resp, info)
	}

	responseBody, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}

	if resp.StatusCode != http.StatusOK {
		// 上游错误结构不固定，原样透传状态码与响应体便于排查。
		return nil, types.NewOpenAIError(
			fmt.Errorf("seedream image generation failed: %s", strings.TrimSpace(string(responseBody))),
			types.ErrorCodeBadResponse,
			resp.StatusCode,
		)
	}

	var upstream seedreamImageResponse
	if err := common.Unmarshal(responseBody, &upstream); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if len(upstream.Data) == 0 {
		return nil, types.NewOpenAIError(fmt.Errorf("seedream image response contains no data"), types.ErrorCodeBadResponseBody, http.StatusBadGateway)
	}

	data := make([]map[string]string, 0, len(upstream.Data))
	for _, item := range upstream.Data {
		entry := make(map[string]string, 3)
		if item.URL != "" {
			entry["url"] = item.URL
		}
		if item.B64JSON != "" {
			entry["b64_json"] = item.B64JSON
		}
		if item.Size != "" {
			entry["size"] = item.Size
		}
		if len(entry) == 0 {
			continue
		}
		data = append(data, entry)
	}
	if len(data) == 0 {
		return nil, types.NewOpenAIError(fmt.Errorf("seedream image response contains no usable image"), types.ErrorCodeBadResponseBody, http.StatusBadGateway)
	}

	created := upstream.Created
	if created == 0 {
		created = time.Now().Unix()
	}
	totalTokens := 0
	if upstream.TokenHubUsage != nil {
		totalTokens = upstream.TokenHubUsage.TotalTokens
	}

	// 计费基于 PromptTokens × 模型倍率 × 分组倍率。
	// 上游只给 total_tokens，因此把它映射到 PromptTokens（CompletionTokens 保持 0），
	// 否则图片计费路径会按 0 token 计费，导致收入流失。
	openAIResponse, err := common.Marshal(map[string]any{
		"created": created,
		"data":    data,
		"usage": map[string]int{
			"prompt_tokens":     totalTokens,
			"completion_tokens": 0,
			"total_tokens":      totalTokens,
		},
	})
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}

	return openai.OpenaiImageHandler(c, info, &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(openAIResponse)),
	})
}

// seedreamImageResponse 是上游同步生图响应。
type seedreamImageResponse struct {
	Created int64 `json:"created"`
	Data    []struct {
		OutputFormat string `json:"output_format"`
		Size         string `json:"size"`
		URL          string `json:"url"`
		B64JSON      string `json:"b64_json"`
	} `json:"data"`
	Model string `json:"model"`
	// TokenHubUsage 是计费依据；上游缺失时保持 nil。
	TokenHubUsage *struct {
		TotalTokens int `json:"total_tokens"`
	} `json:"tokenhub_usage"`
	RequestID string `json:"request_id"`
}
