package doubao

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// 豆包的 content 协议会把 video_url 条目原样转发给上游，
// 因此必须声明支持参考视频定价。
func TestTaskAdaptorSupportsReferenceVideoInput(t *testing.T) {
	assert.True(t, (&TaskAdaptor{}).SupportsReferenceVideoInput())
}
