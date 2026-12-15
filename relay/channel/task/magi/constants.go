package magi

// ModelList 是 magi 直连渠道可路由的模型。
// 上游只提供一个模型名 magi-2；渠道可通过模型映射派生别名。
var ModelList = []string{
	"magi-2",
}

var ChannelName = "magi-video"

const (
	// DefaultBaseURL 留空：上游文档只给出 ${base_url} 占位符，实际网关域名
	// 由部署方在渠道里填写（形如 https://<your-gateway>/v2/llm）。
	// 不预设域名可以避免把用户引向错误地址。
	DefaultBaseURL = ""

	// submitPath 是创建任务的路径后缀，拼在 Base URL 之后。
	submitPath = "/doubao/contents/generations/tasks"

	// resolution1080p 是上游唯一支持的输出分辨率。
	resolution1080p = "1080p"

	// 上游时长硬性范围（秒，含端点），见 API 说明 duration 4~30。
	minDurationSeconds = 4
	maxDurationSeconds = 30

	// 上游 content 数组允许的条目数上限。
	maxContentItems = 21
)

// supportedRatios 是上游允许的宽高比枚举。
var supportedRatios = []string{"21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}

// contentRoles 是上游允许的内容角色。
// reference_image 必须显式填写；仅一张图且无其他媒体时可省略并按 first_frame 处理，
// 但为了计费与行为一致，本适配器不做省略推断。
var contentRoles = map[string]struct{}{
	"reference_image": {},
	"first_frame":     {},
	"last_frame":      {},
	"reference_video": {},
	"reference_audio": {},
}

// contentTypes 是上游允许的 content 项类型。
var contentTypes = map[string]struct{}{
	"text":      {},
	"image_url": {},
	"video_url": {},
	"audio_url": {},
}
