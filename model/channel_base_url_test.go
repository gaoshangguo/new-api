package model

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Base URL 回退必须对越界渠道类型安全：直接索引默认地址表会让
// 未知/超范围类型（例如计数哨兵 ChannelTypeDummy）触发 panic。
func TestGetBaseURLEscapesOutOfRangeChannelType(t *testing.T) {
	empty := ""
	outOfRange := &Channel{Type: constant.ChannelTypeDummy, BaseURL: &empty}
	assert.NotPanics(t, func() {
		assert.Empty(t, outOfRange.GetBaseURL())
	})

	negative := &Channel{Type: -1, BaseURL: &empty}
	assert.NotPanics(t, func() {
		assert.Empty(t, negative.GetBaseURL())
	})
}

// 显式配置的 Base URL 必须优先于类型默认值。
func TestGetBaseURLPrefersExplicitValue(t *testing.T) {
	explicit := "https://gateway.example/v2/llm"
	channel := &Channel{Type: constant.ChannelTypeMagi, BaseURL: &explicit}
	assert.Equal(t, explicit, channel.GetBaseURL())
}

// 未配置时回退到该类型的默认地址（magi 默认为空，由部署方填写）。
func TestGetBaseURLFallsBackToTypeDefault(t *testing.T) {
	empty := ""
	channel := &Channel{Type: constant.ChannelTypeMagi, BaseURL: &empty}
	require.Less(t, constant.ChannelTypeMagi, len(constant.ChannelBaseURLs))
	assert.Equal(t, constant.ChannelBaseURLs[constant.ChannelTypeMagi], channel.GetBaseURL())
	assert.Empty(t, channel.GetBaseURL())
}
