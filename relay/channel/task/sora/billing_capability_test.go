package sora

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Sora 适配器只转发首帧图片，不会把参考视频传给上游；
// 必须保持默认拒绝，防止客户端伪造媒体字段换取参考视频价格。
func TestTaskAdaptorDoesNotSupportReferenceVideoInput(t *testing.T) {
	assert.False(t, (&TaskAdaptor{}).SupportsReferenceVideoInput())
}
