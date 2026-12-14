package tencent

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	taskcommon "github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
)

// TaskAdaptor 实现腾讯云 TokenHub 的 WAND 视频生成协议。
// 覆盖的模型族（端点/请求/响应各不相同，见各 family 文件）：
//   - MiniMax（minimax-video-*）：V1 扁平参数 / V2 content 数组
//   - PixVerse（pixverse-video-*）
//   - Kling（kling-video-*）
//   - Vidu（vidu-video-*）
//   - Hy 混元（hy-video-*）
//
// 鉴权为 Authorization: Bearer <TokenHub API Key>。
// 参考 https://cloud.tencent.com/document/product/1823/135738
type TaskAdaptor struct {
	taskcommon.BaseBilling
	ChannelType int
	apiKey      string
	baseURL     string
	// req 由 ValidateRequestAndSetAction 缓存，供 BuildRequestURL 选择提交端点
	//（不同能力对应不同子端点，BuildRequestURL 拿不到 gin context）。
	req *relaycommon.TaskSubmitReq
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	a.ChannelType = info.ChannelType
	a.baseURL = model.WandBaseURL(info.ChannelBaseUrl)
	a.apiKey = info.ApiKey
}

func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) (taskErr *taskdto.TaskError) {
	route := service.GetWandRoute(c)
	var req relaycommon.TaskSubmitReq
	if route != nil && route.NativeVideo != nil {
		input := route.NativeVideo
		var prompts []string
		for _, item := range route.Content {
			if item.Type == "text" {
				prompts = append(prompts, item.Text)
			}
		}
		req = relaycommon.TaskSubmitReq{
			Model: input.Model, Prompt: strings.Join(prompts, "\n"), Size: input.Resolution, WandContent: route.Content,
			Metadata: map[string]any{"resolution": input.Resolution, "ratio": input.Ratio},
		}
		if input.Duration != nil {
			if err := validateVegaDuration(*input.Duration); err != nil {
				return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
			}
			req.Duration = *input.Duration
		}
	} else {
		if err := common.UnmarshalBodyReusable(c, &req); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_json", http.StatusBadRequest)
		}
		if route != nil && len(route.Content) > 0 {
			if req.Image != "" || req.InputReference != "" || len(req.Images) > 0 {
				return service.TaskErrorWrapperLocal(errors.New("metadata.references cannot be combined with image inputs"), "invalid_references", http.StatusBadRequest)
			}
			req.WandContent = append([]taskdto.WandVideoContent{{Type: "text", Text: req.Prompt}}, route.Content...)
		}
	}
	if taskErr = relaycommon.ValidateVideoTaskRequest(c, info, req); taskErr != nil {
		return taskErr
	}
	normalized, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	if route != nil {
		if err := validateVegaDuration(resolveDurationSeconds(normalized, (&vegaFamily{}).defaultDuration())); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
	}
	for _, image := range normalized.Images {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(image)), "asset:") {
			return service.TaskErrorWrapperLocal(errors.New("use metadata.references or the native WAND content field for registered assets"), "invalid_references", http.StatusBadRequest)
		}
	}
	a.req = &normalized
	return nil
}

// SupportsReferenceVideoInput WAND 渠道会把客户端提交的参考视频媒体转发给上游，
// 因此参考视频确实参与生成，可以按参考视频价格计费。
func (a *TaskAdaptor) SupportsReferenceVideoInput() bool {
	return true
}

// EstimateBilling 返回时长（秒）作为计费倍率；按时长计费模型叠加分辨率倍率。
func (a *TaskAdaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil
	}
	family := familyForModel(info.UpstreamModelName)
	fallbackSeconds := 6
	if family != nil {
		fallbackSeconds = family.defaultDuration()
	}
	ratios := map[string]float64{
		"seconds": float64(resolveDurationSeconds(req, fallbackSeconds)),
	}
	billingMode := billing_setting.GetBillingMode(info.OriginModelName)
	size := req.Size
	if len(req.WandContent) > 0 {
		// Price the resolution sent to Vega, including the model's default.
		size = vegaResolution(req, info.UpstreamModelName)
		if billingMode == billing_setting.BillingModeVideoToken {
			req.Size = size
			req.Metadata = map[string]any{"resolution": size}
			spec := relaycommon.ResolveVideoBillingSpec(req)
			info.VideoBillingSpec = &spec
		}
	}
	if billingMode == billing_setting.BillingModePerDuration {
		if size == "" {
			size = "720x1280"
		}
		if ratio, ok := billing_setting.GetBillingDurationResolutionRatio(info.OriginModelName, size, info.HasReferenceVideo); ok && ratio != 1.0 {
			ratios["resolution"] = ratio
		}
	}
	return ratios
}

func (a *TaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	family := familyForModel(info.UpstreamModelName)
	if family == nil {
		return "", fmt.Errorf("unsupported wand model: %s", info.UpstreamModelName)
	}
	req := relaycommon.TaskSubmitReq{}
	if a.req != nil {
		req = *a.req
	}
	return a.baseURL + family.buildSubmitURL(req, info), nil
}

func (a *TaskAdaptor) BuildRequestHeader(_ *gin.Context, req *http.Request, _ *relaycommon.RelayInfo) error {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	return nil
}

func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil, err
	}

	family := familyForModel(info.UpstreamModelName)
	if family == nil {
		return nil, fmt.Errorf("unsupported wand model: %s", info.UpstreamModelName)
	}
	payload, err := family.buildSubmitBody(req, info)
	if err != nil {
		return nil, errors.Wrap(err, "convert request payload failed")
	}

	data, err := common.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	resp, err := channel.DoTaskApiRequest(a, c, info, requestBody)
	if err == nil && resp != nil && resp.StatusCode == http.StatusCreated {
		// WAND-Vega 提交成功返回 201 Created；任务提交链路只把 200 视为成功。
		resp.StatusCode = http.StatusOK
	}
	return resp, err
}

func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (taskID string, taskData []byte, taskErr *taskdto.TaskError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		taskErr = service.TaskErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError)
		return
	}
	_ = resp.Body.Close()

	family := familyForModel(info.UpstreamModelName)
	if family == nil {
		taskErr = service.TaskErrorWrapper(
			fmt.Errorf("unsupported wand model: %s", info.UpstreamModelName),
			"invalid_model",
			http.StatusBadRequest,
		)
		return
	}

	upstreamID, err := family.parseSubmit(responseBody, info.UpstreamModelName)
	if err != nil {
		taskErr = service.TaskErrorWrapper(err, "submit_failed", http.StatusBadRequest)
		return
	}
	if c.FullPath() == constant.WandTasksPath {
		return upstreamID, responseBody, nil
	}

	ov := dto.NewOpenAIVideo()
	ov.ID = info.PublicTaskID
	ov.TaskID = info.PublicTaskID
	ov.CreatedAt = time.Now().Unix()
	ov.Model = info.OriginModelName

	c.JSON(http.StatusOK, ov)
	return upstreamID, responseBody, nil
}

func (a *TaskAdaptor) GetModelList() []string {
	return ModelList
}

func (a *TaskAdaptor) GetChannelName() string {
	return ChannelName
}

// FetchTask 按模型族选择查询端点。
func (a *TaskAdaptor) FetchTask(baseUrl, key string, body map[string]any, proxy string) (*http.Response, error) {
	taskID, _ := body["task_id"].(string)
	if taskID == "" {
		return nil, fmt.Errorf("invalid task_id")
	}
	modelName, _ := body["model"].(string)

	family := familyForModel(modelName)
	if family == nil {
		return nil, fmt.Errorf("unsupported wand model: %s", modelName)
	}

	uri := fmt.Sprintf("%s%s/%s", model.WandBaseURL(baseUrl), family.queryEndpoint(modelName), taskID)
	req, err := http.NewRequest(http.MethodGet, uri, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)

	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("new proxy http client failed: %w", err)
	}
	return client.Do(req)
}

// ParseTaskResult 通过响应结构识别模型族后委托对应解析器。
func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	family := familyForResponse(respBody)
	if family == nil {
		return nil, errors.New(fmt.Sprintf("unmarshal wand task result failed: %s", string(respBody)))
	}
	return family.parseQuery(respBody)
}

func (a *TaskAdaptor) ConvertToOpenAIVideo(originTask *model.Task) ([]byte, error) {
	openAIVideo := originTask.ToOpenAIVideo()
	if originTask.Status == model.TaskStatusFailure {
		openAIVideo.Error = &dto.OpenAIVideoError{
			Message: originTask.FailReason,
			Code:    "1",
		}
	}
	jsonData, err := common.Marshal(openAIVideo)
	if err != nil {
		return nil, errors.Wrap(err, "marshal openai video failed")
	}
	return jsonData, nil
}
