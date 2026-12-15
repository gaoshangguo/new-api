package magi

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 渠道类型必须是独立值，不能与其他类型复用，
// 否则 magi 的路径/状态差异会污染其他通道。
func TestChannelTypeIsUnique(t *testing.T) {
	assert.Equal(t, 61, constant.ChannelTypeMagi)
	assert.Equal(t, "Magi", constant.GetChannelTypeName(constant.ChannelTypeMagi))
	assert.NotEqual(t, constant.ChannelTypeDummy, constant.ChannelTypeMagi,
		"ChannelTypeDummy is the count sentinel and must stay after all real types")
}

// 默认 Base URL 必须留空：上游只给 ${base_url} 占位符，
// 预设域名会把用户导向错误地址。
func TestDefaultBaseURLEmpty(t *testing.T) {
	assert.Empty(t, DefaultBaseURL)
}

// 适配器不得声明会处理 magi 之外的模型，
// 避免模型列表被错误合并到其他渠道。
func TestModelListMatchesUpstream(t *testing.T) {
	assert.Equal(t, []string{"magi-2"}, ModelList)
}

// 请求体只能包含上游支持的字段：豆包专有字段不得透传，
// 否则可能触发上游 400 或行为不一致。
func TestRequestPayloadOmitsUnsupportedDoubaoFields(t *testing.T) {
	req := &relaycommon.TaskSubmitReq{
		Model:    "magi-2",
		Prompt:   "a cat",
		Duration: 5,
		Metadata: map[string]interface{}{
			"draft":        true,
			"tools":        []interface{}{map[string]interface{}{"type": "web_search"}},
			"camera_fixed": true,
			"priority":     5,
		},
	}

	payload, err := (&TaskAdaptor{}).convertToRequestPayload(req)
	require.NoError(t, err)

	data, err := common.Marshal(payload)
	require.NoError(t, err)

	// requestPayload 未声明这些字段，序列化后不应出现。
	for _, field := range []string{"draft", "tools", "camera_fixed", "priority"} {
		assert.NotContains(t, string(data), `"`+field+`"`, "unsupported field %q must not be forwarded", field)
	}
}
