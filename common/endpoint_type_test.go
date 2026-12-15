package common

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
)

// magi 是异步视频生成通道，必须只暴露视频端点。
// 若落入默认分支会被声明为 OpenAI 端点，导致模型列表与定价页错误归类。
func TestGetEndpointTypesByChannelTypeMagiIsVideoOnly(t *testing.T) {
	endpoints := GetEndpointTypesByChannelType(constant.ChannelTypeMagi, "magi-2")
	assert.Equal(t, []constant.EndpointType{constant.EndpointTypeOpenAIVideo}, endpoints)
}

// 既有视频通道的端点声明不能因为新增 magi 而改变。
func TestGetEndpointTypesByChannelTypeSoraUnchanged(t *testing.T) {
	endpoints := GetEndpointTypesByChannelType(constant.ChannelTypeSora, "sora-2")
	assert.Equal(t, []constant.EndpointType{constant.EndpointTypeOpenAIVideo}, endpoints)
}
