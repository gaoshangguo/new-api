package taskcommon

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestBaseBillingDeniesReferenceVideoByDefault 保护计费安全边界：
// 未显式声明支持的适配器一律按"不转发参考视频"处理，否则客户端可以塞入
// 上游根本不读取的媒体字段换取更低的参考视频价格。
func TestBaseBillingDeniesReferenceVideoByDefault(t *testing.T) {
	assert.False(t, (BaseBilling{}).SupportsReferenceVideoInput())
}
