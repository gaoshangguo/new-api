package billing_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setDurationPrices 直接写入包级配置并返回清理函数，避免测试互相污染。
func setDurationPrices(model string, prices map[string]float64) func() {
	billingSetting.BillingDurationPrice[model] = prices
	return func() {
		delete(billingSetting.BillingDurationPrice, model)
	}
}

// setDurationPricesRef 写入参考视频时长单价表并返回清理函数。
func setDurationPricesRef(model string, prices map[string]float64) func() {
	billingSetting.BillingDurationPriceRef[model] = prices
	return func() {
		delete(billingSetting.BillingDurationPriceRef, model)
	}
}

// setTokenPrices 直接写入包级 token 单价配置并返回清理函数。
func setTokenPrices(model string, prices map[string]float64) func() {
	billingSetting.BillingTokenPrice[model] = prices
	return func() {
		delete(billingSetting.BillingTokenPrice, model)
	}
}

// setTokenPricesRef 写入参考视频 token 单价表并返回清理函数。
func setTokenPricesRef(model string, prices map[string]float64) func() {
	billingSetting.BillingTokenPriceRef[model] = prices
	return func() {
		delete(billingSetting.BillingTokenPriceRef, model)
	}
}

func TestNormalizeResolution(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"720p", DurationPrice720p},
		{"1080p", DurationPrice1080p},
		{"4k", DurationPrice4k},
		{"4K", DurationPrice4k},
		{"1080P", DurationPrice1080p},
		{"3840x2160", DurationPrice4k},
		{"1920x1080", DurationPrice1080p},
		{"1280x720", DurationPrice720p},
		{"fullhd", DurationPrice1080p},
		{"", ""},
		{"1792x1024", ""},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, NormalizeResolution(tt.raw), "NormalizeResolution(%q)", tt.raw)
	}
}

func TestGetBillingDurationPriceBasePriority(t *testing.T) {
	cleanup := setDurationPrices("seedance-test", map[string]float64{
		"1080p": 0.041,
		"4k":    0.081,
	})
	defer cleanup()

	// 无 default/720p 时，按档位顺序取 1080p
	price, ok := GetBillingDurationPrice("seedance-test", false)
	require.True(t, ok)
	assert.Equal(t, 0.041, price)

	// default 优先
	cleanup2 := setDurationPrices("seedance-test", map[string]float64{
		"default": 0.02,
		"720p":    0.027,
	})
	defer cleanup2()
	price, ok = GetBillingDurationPrice("seedance-test", false)
	require.True(t, ok)
	assert.Equal(t, 0.02, price)

	// 未配置返回 false
	_, ok = GetBillingDurationPrice("unset-model", false)
	assert.False(t, ok)
}

func TestGetBillingDurationResolutionRatio(t *testing.T) {
	// default 0.027 作为基准；1080p=0.041，4k=0.081
	cleanup := setDurationPrices("seedance-test", map[string]float64{
		"default": 0.027,
		"1080p":   0.041,
		"4k":      0.081,
	})
	defer cleanup()

	// 720p（未单独配置）→ 兜底 default，倍率 1.0
	ratio, ok := GetBillingDurationResolutionRatio("seedance-test", "720p", false)
	require.True(t, ok)
	assert.Equal(t, 1.0, ratio)

	// 1080p → 0.041/0.027
	ratio, ok = GetBillingDurationResolutionRatio("seedance-test", "1080p", false)
	require.True(t, ok)
	assert.InDelta(t, 0.041/0.027, ratio, 1e-9)

	// 4k → 0.081/0.027
	ratio, ok = GetBillingDurationResolutionRatio("seedance-test", "4K", false)
	require.True(t, ok)
	assert.InDelta(t, 0.081/0.027, ratio, 1e-9)

	// 分辨率不在档位列表 → 兜底，倍率 1.0
	ratio, ok = GetBillingDurationResolutionRatio("seedance-test", "1792x1024", false)
	require.True(t, ok)
	assert.Equal(t, 1.0, ratio)

	// 未配置时长单价 → (0, false)
	_, ok = GetBillingDurationResolutionRatio("unset-model", "1080p", false)
	assert.False(t, ok)
}

// TestGetBillingDurationResolutionRatioRefVideo 覆盖参考视频价表的取价与回落：
// 参考视频请求优先用参考视频表，缺失档位回落到基础表，倍率始终等于档位价/锚点价。
func TestGetBillingDurationResolutionRatioRefVideo(t *testing.T) {
	cleanupBase := setDurationPrices("seedance-ref", map[string]float64{
		"default": 0.04,
		"720p":    0.02,
		"1080p":   0.06,
	})
	defer cleanupBase()
	cleanupRef := setDurationPricesRef("seedance-ref", map[string]float64{
		"default": 0.03,
		"1080p":   0.045,
	})
	defer cleanupRef()

	// 参考视频锚点价取参考视频表 default
	price, ok := GetBillingDurationPrice("seedance-ref", true)
	require.True(t, ok)
	assert.Equal(t, 0.03, price)

	// 无参考视频锚点价取基础表 default
	price, ok = GetBillingDurationPrice("seedance-ref", false)
	require.True(t, ok)
	assert.Equal(t, 0.04, price)

	// 参考视频 1080p → 参考视频表 0.045 / 0.03
	ratio, ok := GetBillingDurationResolutionRatio("seedance-ref", "1080p", true)
	require.True(t, ok)
	assert.InDelta(t, 0.045/0.03, ratio, 1e-9)

	// 参考视频 720p 未在参考视频表配置 → 回落基础表 0.02 / 0.03
	ratio, ok = GetBillingDurationResolutionRatio("seedance-ref", "720p", true)
	require.True(t, ok)
	assert.InDelta(t, 0.02/0.03, ratio, 1e-9)

	// 无参考视频 720p → 基础表 0.02 / 0.04
	ratio, ok = GetBillingDurationResolutionRatio("seedance-ref", "720p", false)
	require.True(t, ok)
	assert.InDelta(t, 0.02/0.04, ratio, 1e-9)

	// 仅参考视频表配置了价格时，普通请求仍视为未定价，不能套用参考视频价
	cleanupOnlyRef := setDurationPricesRef("ref-only", map[string]float64{"default": 0.05})
	defer cleanupOnlyRef()
	_, ok = GetBillingDurationResolutionRatio("ref-only", "720p", false)
	assert.False(t, ok)

	// 参考视频请求可以使用仅参考视频表的配置
	price, ok = GetBillingDurationPrice("ref-only", true)
	require.True(t, ok)
	assert.Equal(t, 0.05, price)
}

func TestGetBillingTokenPriceTierPriority(t *testing.T) {
	cleanup := setTokenPrices("video-token-test", map[string]float64{
		"720p":  1.2,
		"1080p": 1.8,
		"4k":    4.5,
	})
	defer cleanup()

	// 精确档位命中
	price, tier, ok := GetBillingTokenPrice("video-token-test", "1080p", false)
	require.True(t, ok)
	assert.Equal(t, "1080p", tier)
	assert.Equal(t, 1.8, price)

	// 原始尺寸字符串归一化后命中
	price, tier, ok = GetBillingTokenPrice("video-token-test", "3840x2160", false)
	require.True(t, ok)
	assert.Equal(t, "4k", tier)
	assert.Equal(t, 4.5, price)

	// 未知分辨率且无 default → 取已配置档位的最小值，避免算出 0 元
	price, tier, ok = GetBillingTokenPrice("video-token-test", "1792x1024", false)
	require.True(t, ok)
	assert.Equal(t, "720p", tier)
	assert.Equal(t, 1.2, price)

	// default 优先于最小档位
	cleanup2 := setTokenPrices("video-token-test", map[string]float64{
		"720p":    1.2,
		"1080p":   1.8,
		"default": 1.5,
	})
	defer cleanup2()
	price, tier, ok = GetBillingTokenPrice("video-token-test", "1792x1024", false)
	require.True(t, ok)
	assert.Equal(t, "default", tier)
	assert.Equal(t, 1.5, price)

	// 未配置 → false
	_, _, ok = GetBillingTokenPrice("unset-model", "1080p", false)
	assert.False(t, ok)
}

// TestGetBillingTokenPriceRefVideo 覆盖参考视频 token 价表的取价与回落。
func TestGetBillingTokenPriceRefVideo(t *testing.T) {
	cleanupBase := setTokenPrices("video-token-ref", map[string]float64{
		"720p":  1.2,
		"1080p": 1.8,
	})
	defer cleanupBase()
	cleanupRef := setTokenPricesRef("video-token-ref", map[string]float64{
		"1080p": 1.4,
	})
	defer cleanupRef()

	// 参考视频请求命中参考视频表
	price, tier, ok := GetBillingTokenPrice("video-token-ref", "1080p", true)
	require.True(t, ok)
	assert.Equal(t, "1080p", tier)
	assert.Equal(t, 1.4, price)

	// 参考视频表未覆盖的档位回落到基础表
	price, tier, ok = GetBillingTokenPrice("video-token-ref", "720p", true)
	require.True(t, ok)
	assert.Equal(t, "720p", tier)
	assert.Equal(t, 1.2, price)

	// 无参考视频请求只读基础表
	price, _, ok = GetBillingTokenPrice("video-token-ref", "1080p", false)
	require.True(t, ok)
	assert.Equal(t, 1.8, price)
}

func TestGetBillingTokenPricesReturnsCopy(t *testing.T) {
	cleanup := setTokenPrices("video-token-copy", map[string]float64{"1080p": 2})
	defer cleanup()

	prices := GetBillingTokenPrices("video-token-copy")
	require.Equal(t, map[string]float64{"1080p": 2}, prices)

	// 修改返回值不得影响包级配置
	prices["1080p"] = 99
	price, _, ok := GetBillingTokenPrice("video-token-copy", "1080p", false)
	require.True(t, ok)
	assert.Equal(t, 2.0, price)
}
