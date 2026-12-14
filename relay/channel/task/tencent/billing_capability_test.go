package tencent

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// WAND 渠道确实会把客户端提交的参考视频媒体转发给上游，因此必须声明支持；
// 缺少该声明会让所有参考视频请求按普通价格计费（少收）。
func TestTaskAdaptorSupportsReferenceVideoInput(t *testing.T) {
	assert.True(t, (&TaskAdaptor{}).SupportsReferenceVideoInput())
}
