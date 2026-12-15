package magi

import "github.com/QuantumNous/new-api/relaykit/dto"

// ============================
// 请求结构（doubao 直连协议）
// ============================

// MediaURL 是媒体地址包装，上游格式为 {"url": "..."}。
type MediaURL struct {
	URL string `json:"url,omitempty"`
}

// ContentItem 对应上游 content 数组的一项。
// 媒体项的 type 必须与所填字段同名（image_url 项填 image_url 对象）。
type ContentItem struct {
	Type     string    `json:"type,omitempty"`
	Text     string    `json:"text,omitempty"`
	ImageURL *MediaURL `json:"image_url,omitempty"`
	VideoURL *MediaURL `json:"video_url,omitempty"`
	AudioURL *MediaURL `json:"audio_url,omitempty"`
	Role     string    `json:"role,omitempty"`
}

// requestPayload 是创建任务的请求体。
// 只声明 magi-2 支持的字段：上游对未知字段不做保证，多余的豆包专有参数
// （draft/tools/camera_fixed 等）不得透传。
type requestPayload struct {
	Model            string         `json:"model"`
	Content          []ContentItem  `json:"content"`
	Duration         *dto.IntValue  `json:"duration,omitempty"`
	Ratio            string         `json:"ratio,omitempty"`
	Resolution       string         `json:"resolution,omitempty"`
	Seed             *dto.IntValue  `json:"seed,omitempty"`
	GenerateAudio    *dto.BoolValue `json:"generate_audio,omitempty"`
	EnhancePrompt    *dto.BoolValue `json:"enhance_prompt,omitempty"`
	OmniReferenceTyp string         `json:"omni_reference_task_type,omitempty"`
	Watermark        *dto.BoolValue `json:"watermark,omitempty"`
}

// ============================
// 响应结构
// ============================

// createResponse 是创建任务的响应，只返回任务 ID。
type createResponse struct {
	ID string `json:"id"`
}

// queryResponse 是查询任务的响应。
// usage 字段在 magi-2 中不存在，因此不声明；视频 token 计费只能依赖提交时估算。
type queryResponse struct {
	ID       string `json:"id"`
	Model    string `json:"model"`
	Status   string `json:"status"`
	Duration int    `json:"duration"`
	Ratio    string `json:"ratio"`
	// Resolution 是实际输出分辨率，例如 "1080p"。
	Resolution string `json:"resolution"`
	Seed       int    `json:"seed"`
	// FramesPerSecond 是上游实际帧率，用于按 token 估算时校正。
	FramesPerSecond int `json:"framespersecond"`
	Content         struct {
		VideoURL string `json:"video_url"`
	} `json:"content"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	CreatedAt int64 `json:"created_at"`
	UpdatedAt int64 `json:"updated_at"`
}
