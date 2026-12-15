package magi

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
	"github.com/samber/lo"
)

// ============================
// Adaptor implementation
// ============================

// TaskAdaptor 实现 magi-2（Sand AI）视频生成接入。
//
// 上游使用"doubao 直连"协议：请求体与豆包一致（content 数组 + duration + ratio），
// 但路径前缀（/v2/llm/doubao）、状态枚举（含 expired/cancelled）、
// 结果下载鉴权（必须带 Bearer token）与豆包官方渠道都不同，
// 因此单独成渠道类型，避免污染既有豆包适配器。
type TaskAdaptor struct {
	taskcommon.BaseBilling
	ChannelType int
	apiKey      string
	baseURL     string
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	a.ChannelType = info.ChannelType
	a.baseURL = strings.TrimRight(info.ChannelBaseUrl, "/")
	a.apiKey = info.ApiKey
}

// SupportsReferenceVideoInput magi-2 支持参考视频输入，且 video_url 会原样
// 转发给上游参与生成，因此可以按参考视频价格计费。
func (a *TaskAdaptor) SupportsReferenceVideoInput() bool {
	return true
}

// ValidateRequestAndSetAction 解析并校验 magi-2 请求。
//
// 上游对 duration/ratio/resolution/content 都有硬性约束，这里提前拒绝不合规
// 请求，避免把用户额度消耗在被上游拒绝的任务上。duration 同时是计费乘数，
// 必须在进入计费链路前钳制到上游范围内。
func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) (taskErr *taskdto.TaskError) {
	if taskErr = relaycommon.ValidateBasicTaskRequest(c, info, constant.TaskActionGenerate); taskErr != nil {
		return taskErr
	}

	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}

	if _, err := a.convertToRequestPayload(&req); err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	return nil
}

// EstimateBilling 返回时长与分辨率倍率。
//
// magi-2 上游不返回 usage/token，因此按 token 计费时只能以提交时的估算结算；
// 按时长计费则可精确按 duration 结算。两种模式都支持，由管理员按模型选择。
func (a *TaskAdaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil
	}

	payload, err := a.convertToRequestPayload(&req)
	if err != nil {
		// 校验阶段已经拦下非法请求；这里再失败说明请求在转换后被改动，
		// 按最短时长保守估算，避免漏计费。
		return map[string]float64{relaycommon.OtherRatioSeconds: float64(minDurationSeconds)}
	}

	ratios := make(map[string]float64)
	seconds := payloadSeconds(payload)
	ratios[relaycommon.OtherRatioSeconds] = float64(seconds)

	// 按时长计费：分辨率单价从配置读取，倍率必须与基础价同变体解析。
	// magi-2 只输出 1080p，因此分辨率倍率通常为 1，但仍按实际输出档位解析，
	// 便于管理员为 1080p 单独配置价格。
	if billing_setting.GetBillingMode(info.OriginModelName) == billing_setting.BillingModePerDuration {
		if ratio, ok := billing_setting.GetBillingDurationResolutionRatio(info.OriginModelName, resolution1080p, info.HasReferenceVideo); ok && ratio != 1.0 {
			ratios["resolution"] = ratio
		}
	}
	return ratios
}

// payloadSeconds 返回请求 payload 的实际时长，缺失时回落到上限内最小值。
func payloadSeconds(payload *requestPayload) int {
	if payload != nil && payload.Duration != nil {
		if seconds := int(*payload.Duration); seconds > 0 {
			return min(seconds, relaycommon.MaxTaskDurationSeconds)
		}
	}
	return minDurationSeconds
}

// BuildRequestURL 构造创建任务的上游地址。
//
// Base URL 由渠道配置提供（形如 https://<gateway>/v2/llm）。缺失时直接报错，
// 避免把请求发到无效地址。
func (a *TaskAdaptor) BuildRequestURL(_ *relaycommon.RelayInfo) (string, error) {
	if a.baseURL == "" {
		return "", fmt.Errorf("magi channel base URL is required, for example https://<gateway>/v2/llm")
	}
	return a.baseURL + submitPath, nil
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

	payload, err := a.convertToRequestPayload(&req)
	if err != nil {
		return nil, err
	}
	if info.IsModelMapped {
		payload.Model = info.UpstreamModelName
	} else {
		info.UpstreamModelName = payload.Model
	}

	data, err := common.Marshal(payload)
	if err != nil {
		return nil, errors.Wrap(err, "marshal magi request payload failed")
	}
	return bytes.NewReader(data), nil
}

func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, requestBody)
}

func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (taskID string, taskData []byte, taskErr *taskdto.TaskError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", nil, service.TaskErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError)
	}
	_ = resp.Body.Close()

	var created createResponse
	if err := common.Unmarshal(responseBody, &created); err != nil {
		return "", nil, service.TaskErrorWrapper(errors.Wrapf(err, "body: %s", responseBody), "unmarshal_response_body_failed", http.StatusInternalServerError)
	}
	if strings.TrimSpace(created.ID) == "" {
		return "", nil, service.TaskErrorWrapper(fmt.Errorf("task_id is empty"), "invalid_response", http.StatusInternalServerError)
	}

	ov := dto.NewOpenAIVideo()
	ov.ID = info.PublicTaskID
	ov.TaskID = info.PublicTaskID
	ov.CreatedAt = time.Now().Unix()
	ov.Model = info.OriginModelName
	c.JSON(http.StatusOK, ov)

	return created.ID, responseBody, nil
}

// FetchTask 查询任务状态。
func (a *TaskAdaptor) FetchTask(baseUrl, key string, body map[string]any, proxy string) (*http.Response, error) {
	baseUrl = strings.TrimRight(baseUrl, "/")
	if baseUrl == "" {
		return nil, fmt.Errorf("magi channel base URL is required")
	}

	taskID, ok := body["task_id"].(string)
	if !ok || strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("invalid task_id")
	}

	req, err := http.NewRequest(http.MethodGet, baseUrl+submitPath+"/"+taskID, nil)
	if err != nil {
		return nil, err
	}
	// 查询接口只需要认证头，不需要 Content-Type。
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)

	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("new proxy http client failed: %w", err)
	}
	return client.Do(req)
}

func (a *TaskAdaptor) GetModelList() []string {
	return ModelList
}

func (a *TaskAdaptor) GetChannelName() string {
	return ChannelName
}

// ============================
// 请求构造与校验
// ============================

// convertToRequestPayload 把通用任务请求转换为 magi-2 请求体，并做上游约束校验。
//
// 校验覆盖：模型名、content 条目数与类型/角色、文本项数量、duration 范围、
// ratio 枚举、resolution 固定值，以及首尾帧模式不能混入普通参考媒体。
func (a *TaskAdaptor) convertToRequestPayload(req *relaycommon.TaskSubmitReq) (*requestPayload, error) {
	modelName := strings.TrimSpace(req.Model)
	if modelName == "" {
		return nil, fmt.Errorf("model field is required")
	}

	content, err := a.buildContent(req)
	if err != nil {
		return nil, err
	}
	if len(content) == 0 || len(content) > maxContentItems {
		return nil, fmt.Errorf("content must contain 1 to %d items", maxContentItems)
	}

	seconds, err := resolveDuration(req)
	if err != nil {
		return nil, err
	}

	ratio, err := resolveRatio(req)
	if err != nil {
		return nil, err
	}

	if err := validateResolution(req); err != nil {
		return nil, err
	}
	if err := validateContentRoles(content); err != nil {
		return nil, err
	}

	return &requestPayload{
		Model:      modelName,
		Content:    content,
		Duration:   lo.ToPtr(dto.IntValue(seconds)),
		Ratio:      ratio,
		Resolution: resolution1080p,
	}, nil
}

// buildContent 组装 content 数组：显式 media/content 优先，其次兼容
// images/size 等通用字段，最后补一个文本项。
func (a *TaskAdaptor) buildContent(req *relaycommon.TaskSubmitReq) ([]ContentItem, error) {
	var mirror requestPayload
	if err := taskcommon.UnmarshalMetadata(req.Metadata, &mirror); err != nil {
		return nil, errors.Wrap(err, "unmarshal metadata failed")
	}

	content := make([]ContentItem, 0, len(mirror.Content)+len(req.Images)+1)
	for _, item := range mirror.Content {
		if _, ok := contentTypes[item.Type]; !ok {
			return nil, fmt.Errorf("unsupported content type: %s", item.Type)
		}
		content = append(content, item)
	}

	// 通用字段（images / image）在上游协议里等价于普通参考图，
	// 必须显式标注 role=reference_image，否则上游不会按参考图处理。
	for _, imgURL := range req.Images {
		url := strings.TrimSpace(imgURL)
		if url == "" {
			continue
		}
		content = append(content, ContentItem{
			Type:     "image_url",
			Role:     "reference_image",
			ImageURL: &MediaURL{URL: url},
		})
	}

	// 文本项：上游要求最多一个，且纯文本生成时必须有非空文本。
	prompt := strings.TrimSpace(req.Prompt)
	hasText := false
	for _, item := range content {
		if item.Type == "text" {
			hasText = true
			break
		}
	}
	if !hasText && prompt != "" {
		content = append([]ContentItem{{Type: "text", Text: prompt}}, content...)
	}
	if !hasText && prompt == "" && len(content) == 0 {
		return nil, fmt.Errorf("prompt or media content is required")
	}

	return content, nil
}

// resolveDuration 解析并校验时长。duration 既是上游必填项，也是计费乘数，
// 超出 4~30 秒会被上游拒绝，因此在进入计费前就拒绝。
func resolveDuration(req *relaycommon.TaskSubmitReq) (int, error) {
	seconds := req.Duration
	if seconds <= 0 && req.Seconds != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(req.Seconds))
		if err != nil {
			return 0, fmt.Errorf("seconds must be an integer")
		}
		seconds = parsed
	}
	if seconds == 0 {
		if raw, ok := req.Metadata["duration"]; ok {
			switch typed := raw.(type) {
			case float64:
				seconds = int(typed)
			case int:
				seconds = typed
			case string:
				parsed, err := strconv.Atoi(strings.TrimSpace(typed))
				if err != nil {
					return 0, fmt.Errorf("metadata.duration must be an integer")
				}
				seconds = parsed
			}
		}
	}
	if seconds < minDurationSeconds || seconds > maxDurationSeconds {
		return 0, fmt.Errorf("duration must be between %d and %d seconds", minDurationSeconds, maxDurationSeconds)
	}
	return seconds, nil
}

// resolveRatio 解析并校验宽高比。上游为必填项，这里给 16:9 兜底以兼容
// 只传 prompt 的调用方。
func resolveRatio(req *relaycommon.TaskSubmitReq) (string, error) {
	ratio := strings.TrimSpace(metadataString(req.Metadata, "ratio", "aspect_ratio"))
	if ratio == "" {
		// 由 size 推导常见比例，无法推导时用 16:9。
		ratio = ratioFromSize(req.Size)
	}
	if ratio == "" {
		ratio = "16:9"
	}
	if !lo.Contains(supportedRatios, ratio) {
		return "", fmt.Errorf("ratio must be one of: %s", strings.Join(supportedRatios, ", "))
	}
	return ratio, nil
}

// metadataString 读取第一个非空的字符串型 metadata 值。
func metadataString(metadata map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		value, ok := metadata[key]
		if !ok {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

// ratioFromSize 把 "1920x1080" 这类尺寸映射到上游支持的比例，无法映射时返回空。
func ratioFromSize(size string) string {
	parts := strings.FieldsFunc(strings.ToLower(strings.TrimSpace(size)), func(r rune) bool {
		return r == 'x' || r == '*' || r == '×'
	})
	if len(parts) != 2 {
		return ""
	}
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return ""
	}
	ratio := float64(w) / float64(h)
	// 允许 2% 误差，按常见比例就近匹配。
	candidates := []struct {
		label string
		value float64
	}{
		{"21:9", 21.0 / 9.0},
		{"16:9", 16.0 / 9.0},
		{"4:3", 4.0 / 3.0},
		{"1:1", 1},
		{"3:4", 3.0 / 4.0},
		{"9:16", 9.0 / 16.0},
	}
	for _, candidate := range candidates {
		if diff := ratio - candidate.value; diff < 0.02 && diff > -0.02 {
			return candidate.label
		}
	}
	return ""
}

// validateResolution 校验分辨率。上游只支持 1080p；省略或空值视为 1080p，
// 其他值直接拒绝，避免用户在不知情下拿到非预期画质。
func validateResolution(req *relaycommon.TaskSubmitReq) error {
	raw := strings.ToLower(strings.TrimSpace(metadataString(req.Metadata, "resolution")))
	if raw == "" {
		raw = strings.ToLower(strings.TrimSpace(req.Size))
	}
	if raw == "" {
		return nil
	}
	// size 可能是 "1920x1080" 形式，只要包含 1080 即视为 1080p。
	if strings.Contains(raw, resolution1080p) || strings.Contains(raw, "1080") || strings.Contains(raw, "1920") {
		return nil
	}
	return fmt.Errorf("resolution must be %s", resolution1080p)
}

// validateContentRoles 校验 content 的角色约束：
// 首尾帧模式不能混入普通参考媒体；普通参考图必须显式声明角色。
func validateContentRoles(content []ContentItem) error {
	frameCount := 0
	referenceCount := 0
	textCount := 0
	roleCount := make(map[string]int)

	for _, item := range content {
		if item.Type == "text" {
			textCount++
			continue
		}
		if item.Role != "" {
			if _, ok := contentRoles[item.Role]; !ok {
				return fmt.Errorf("unsupported content role: %s", item.Role)
			}
			roleCount[item.Role]++
		}
		switch item.Role {
		case "first_frame", "last_frame":
			frameCount++
		case "reference_image", "reference_video", "reference_audio":
			referenceCount++
		default:
			// 媒体项缺少角色：上游仅在"单图且无其他媒体"时按 first_frame 处理，
			// 其余情况会拒绝。这里保守要求显式角色，避免行为歧义。
			return fmt.Errorf("media content item requires an explicit role")
		}
	}

	if textCount > 1 {
		return fmt.Errorf("at most one text content item is allowed")
	}
	if frameCount > 0 && referenceCount > 0 {
		return fmt.Errorf("first/last frame mode cannot be combined with reference media")
	}
	if roleCount["first_frame"] > 1 || roleCount["last_frame"] > 1 {
		return fmt.Errorf("at most one first_frame and one last_frame are allowed")
	}
	return nil
}

// ============================
// 结果解析
// ============================

// ParseTaskResult 解析查询响应。
//
// 与豆包官方不同，magi-2 会返回 expired / cancelled 终态；若不处理会落入
// 未知状态分支被当作"进行中"，导致任务永久轮询且不退款。
func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	var resTask queryResponse
	if err := common.Unmarshal(respBody, &resTask); err != nil {
		return nil, errors.Wrap(err, "unmarshal magi task result failed")
	}

	taskResult := &relaycommon.TaskInfo{Code: 0, TaskID: resTask.ID}

	switch resTask.Status {
	case "queued":
		taskResult.Status = model.TaskStatusQueued
		taskResult.Progress = "20%"
	case "running":
		taskResult.Status = model.TaskStatusInProgress
		taskResult.Progress = "50%"
	case "succeeded":
		taskResult.Status = model.TaskStatusSuccess
		taskResult.Progress = "100%"
		taskResult.Url = resTask.Content.VideoURL
	case "failed", "expired", "cancelled":
		taskResult.Status = model.TaskStatusFailure
		taskResult.Progress = "100%"
		taskResult.Reason = failureReason(resTask)
	default:
		taskResult.Status = model.TaskStatusInProgress
		taskResult.Progress = "30%"
	}

	return taskResult, nil
}

// failureReason 组装失败原因，上游 error 为空时保留状态名便于排查。
func failureReason(resTask queryResponse) string {
	if message := strings.TrimSpace(resTask.Error.Message); message != "" {
		return message
	}
	// cancelled 由本网关或用户取消，不是上游错误，给出明确文案。
	if resTask.Status == "cancelled" {
		return "task cancelled"
	}
	return resTask.Status
}

// ConvertToOpenAIVideo 把任务快照转换为 OpenAI 兼容的视频对象。
func (a *TaskAdaptor) ConvertToOpenAIVideo(originTask *model.Task) ([]byte, error) {
	var resTask queryResponse
	if err := common.Unmarshal(originTask.Data, &resTask); err != nil {
		return nil, errors.Wrap(err, "unmarshal magi task data failed")
	}

	openAIVideo := dto.NewOpenAIVideo()
	openAIVideo.ID = originTask.TaskID
	openAIVideo.TaskID = originTask.TaskID
	openAIVideo.Status = originTask.Status.ToVideoStatus()
	openAIVideo.SetProgressStr(originTask.Progress)
	openAIVideo.SetMetadata("url", originTask.GetResultURL())
	openAIVideo.CreatedAt = originTask.CreatedAt
	openAIVideo.CompletedAt = originTask.UpdatedAt
	openAIVideo.Model = originTask.Properties.OriginModelName

	if originTask.Status == model.TaskStatusFailure {
		openAIVideo.Error = &dto.OpenAIVideoError{
			Message: originTask.FailReason,
			Code:    resTask.Error.Code,
		}
	}

	return common.Marshal(openAIVideo)
}
