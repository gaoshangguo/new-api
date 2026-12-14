package billing_setting

import (
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/samber/lo"
)

const (
	BillingModeRatio          = "ratio"
	BillingModeTieredExpr     = "tiered_expr"
	BillingModePerDuration    = "per_duration"
	BillingModeVideoToken     = "video_token"
	BillingModeField          = "billing_mode"
	BillingExprField          = "billing_expr"
	BillingDurationPriceField = "billing_duration_price"
	BillingTokenPriceField    = "billing_token_price"
	// billing_duration_price_ref / billing_token_price_ref 与不带 _ref 的表
	// 结构完全一致，仅在请求携带参考视频输入时优先取价；未配置的档位回落到
	// 不带 _ref 的基础表。
	BillingDurationPriceRefField = "billing_duration_price_ref"
	BillingTokenPriceRefField    = "billing_token_price_ref"
)

// billing_duration_price 的值是"分辨率档位 → 每秒单价（美元/秒）"的映射。
// "default" 为兜底档位：请求分辨率不在档位列表时按它计费。
//
// billing_token_price 使用同一套分辨率档位键，值语义是"美元 / 100 万 token"，
// 供 video_token 计费模式按输出分辨率选择每 token 单价。
//
// 两张 *_ref 表使用相同的档位键，语义是"请求带参考视频输入时的价格"。
const (
	DurationPriceDefault = "default"
	DurationPrice720p    = "720p"
	DurationPrice1080p   = "1080p"
	DurationPrice4k      = "4k"
)

// BillingSetting is managed by config.GlobalConfig.Register.
// DB keys: billing_setting.billing_mode, billing_setting.billing_expr,
// billing_setting.billing_duration_price, billing_setting.billing_token_price
type BillingSetting struct {
	BillingMode          map[string]string             `json:"billing_mode"`
	BillingExpr          map[string]string             `json:"billing_expr"`
	BillingDurationPrice map[string]map[string]float64 `json:"billing_duration_price"`
	BillingTokenPrice    map[string]map[string]float64 `json:"billing_token_price"`
	// 参考视频输入变体的价格表。结构与基础表一致；仅在请求携带参考视频时
	// 优先取价，未覆盖的档位回落到基础表。
	BillingDurationPriceRef map[string]map[string]float64 `json:"billing_duration_price_ref"`
	BillingTokenPriceRef    map[string]map[string]float64 `json:"billing_token_price_ref"`
}

var billingSetting = BillingSetting{
	BillingMode:             make(map[string]string),
	BillingExpr:             make(map[string]string),
	BillingDurationPrice:    make(map[string]map[string]float64),
	BillingTokenPrice:       make(map[string]map[string]float64),
	BillingDurationPriceRef: make(map[string]map[string]float64),
	BillingTokenPriceRef:    make(map[string]map[string]float64),
}

func init() {
	config.GlobalConfig.Register("billing_setting", &billingSetting)
}

// ---------------------------------------------------------------------------
// Read accessors (hot path, must be fast)
// ---------------------------------------------------------------------------

func GetBillingMode(model string) string {
	if mode, ok := billingSetting.BillingMode[model]; ok {
		return mode
	}
	return BillingModeRatio
}

func GetBillingExpr(model string) (string, bool) {
	expr, ok := billingSetting.BillingExpr[model]
	return expr, ok
}

func GetBillingModeCopy() map[string]string {
	return lo.Assign(billingSetting.BillingMode)
}

func GetBillingExprCopy() map[string]string {
	return lo.Assign(billingSetting.BillingExpr)
}

// GetBillingDurationPrices 返回模型在按时长计费模式下的"分辨率档位 → 每秒单价"
// 映射（键为 DurationPriceDefault/DurationPrice720p/DurationPrice1080p/DurationPrice4k）。
// 返回的是拷贝，调用方不应修改。参考视频变体的价格见 GetBillingDurationPricesRef。
func GetBillingDurationPrices(model string) map[string]float64 {
	return copyPriceTable(billingSetting.BillingDurationPrice[model])
}

// GetBillingDurationPricesRef 返回模型在"请求带参考视频输入"时的时长单价表。
// 该表只覆盖需要差异定价的档位，未覆盖的档位回落到基础表。
func GetBillingDurationPricesRef(model string) map[string]float64 {
	return copyPriceTable(billingSetting.BillingDurationPriceRef[model])
}

func copyPriceTable(prices map[string]float64) map[string]float64 {
	if len(prices) == 0 {
		return nil
	}
	out := make(map[string]float64, len(prices))
	for k, v := range prices {
		out[k] = v
	}
	return out
}

// resolveTierPrice 在基础表与（可选的）参考视频表中解析某一档位的单价。
// refFirst 决定查询顺序：参考视频请求先查参考视频表，其余场景只查基础表，
// 避免参考视频价被套用到普通请求上。两表都未配置该档位时返回 false。
func resolveTierPrice(base, ref map[string]float64, tier string, refFirst bool) (float64, bool) {
	tables := [2]map[string]float64{base, ref}
	if refFirst {
		tables = [2]map[string]float64{ref, base}
	}
	for _, table := range tables {
		if price := table[tier]; price > 0 {
			return price, true
		}
	}
	return 0, false
}

// resolveBillingPrice 解析模型在指定原始分辨率下的单价。
// 优先级：精确档位（参考视频请求先查参考视频表）> default > 已配置档位中的最小值；
// 均未配置时返回 false。第二个返回值是命中的档位键，供日志说明实际使用的是哪一档价格。
func resolveBillingPrice(base, ref map[string]float64, rawResolution string, hasRefVideo bool) (float64, string, bool) {
	if !hasRefVideo {
		ref = nil
	}
	if len(base) == 0 && len(ref) == 0 {
		return 0, "", false
	}
	if tier := NormalizeResolution(rawResolution); tier != "" {
		if price, ok := resolveTierPrice(base, ref, tier, hasRefVideo); ok {
			return price, tier, true
		}
	}
	return resolveFallbackBillingPrice(base, ref, hasRefVideo, []string{DurationPriceDefault})
}

// resolveFallbackBillingPrice 按给定档位顺序解析，最后回落到已配置档位的最小值，
// 保证分辨率未知的请求也拿到确定的价格。
func resolveFallbackBillingPrice(base, ref map[string]float64, hasRefVideo bool, orderedTiers []string) (float64, string, bool) {
	if !hasRefVideo {
		ref = nil
	}
	for _, tier := range orderedTiers {
		if price, ok := resolveTierPrice(base, ref, tier, hasRefVideo); ok {
			return price, tier, true
		}
	}
	if price, key, ok := minTierPrice(base); ok {
		return price, key, true
	}
	return minTierPrice(ref)
}

func minTierPrice(prices map[string]float64) (float64, string, bool) {
	minPrice := math.MaxFloat64
	minKey := ""
	for key, price := range prices {
		if price > 0 && price < minPrice {
			minPrice = price
			minKey = key
		}
	}
	if minKey == "" {
		return 0, "", false
	}
	return minPrice, minKey, true
}

// GetBillingDurationPrice 返回按时长计费模型的基准单价（美元/秒），作为
// ModelPriceHelperPerCall 的固定价基础与分辨率倍率的锚点。解析优先级：
// default > 720p > 1080p > 4k > 其余档位最小值；均未配置时返回 false。
// hasRefVideo 为 true 时优先使用参考视频价表。
func GetBillingDurationPrice(model string, hasRefVideo bool) (float64, bool) {
	price, _, ok := resolveFallbackBillingPrice(
		GetBillingDurationPrices(model),
		GetBillingDurationPricesRef(model),
		hasRefVideo,
		[]string{DurationPriceDefault, DurationPrice720p, DurationPrice1080p, DurationPrice4k},
	)
	if !ok || price <= 0 {
		return 0, false
	}
	return price, true
}

// NormalizeResolution 把请求中的原始分辨率/尺寸字符串归一化为计费档位键。
// 无法识别的输入返回空串，调用方按兜底单价（default）处理。
func NormalizeResolution(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(s, "4k"), strings.Contains(s, "4096"), strings.Contains(s, "3840"):
		return DurationPrice4k
	case strings.Contains(s, "1080"), strings.Contains(s, "fullhd"), strings.Contains(s, "1920"):
		return DurationPrice1080p
	case strings.Contains(s, "720"), strings.Contains(s, "1280"):
		return DurationPrice720p
	}
	return ""
}

// GetBillingDurationResolutionRatio 返回模型在指定原始分辨率下的计费倍率
// （分辨率单价 / 基准单价），供适配器作为 OtherRatio "resolution" 使用。
// 分辨率不在档位列表时返回 1.0（按基准单价计费）。
// 第二个返回值表示该模型是否配置了时长单价。
//
// hasRefVideo 为 true 时优先使用参考视频价表；两张表的锚点与档位价都按同一
// 变体解析，因此 基准价 × 倍率 始终等于该档位的实际单价。
func GetBillingDurationResolutionRatio(model, rawResolution string, hasRefVideo bool) (float64, bool) {
	base, ok := GetBillingDurationPrice(model, hasRefVideo)
	if !ok || base <= 0 {
		return 0, false
	}
	// 档位未命中时按基准价计费，避免用另一变体的价格反推倍率。
	price, _, ok := resolveBillingPrice(
		GetBillingDurationPrices(model),
		GetBillingDurationPricesRef(model),
		rawResolution,
		hasRefVideo,
	)
	if !ok || price <= 0 {
		return 1.0, true
	}
	return price / base, true
}

func GetBillingDurationPriceCopy() map[string]map[string]float64 {
	return copyPriceTableMap(billingSetting.BillingDurationPrice)
}

// GetBillingDurationPriceRefCopy 返回参考视频时长单价的深拷贝。
func GetBillingDurationPriceRefCopy() map[string]map[string]float64 {
	return copyPriceTableMap(billingSetting.BillingDurationPriceRef)
}

func copyPriceTableMap(src map[string]map[string]float64) map[string]map[string]float64 {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]map[string]float64, len(src))
	for model, prices := range src {
		out[model] = copyPriceTable(prices)
	}
	return out
}

// GetBillingTokenPrices 返回模型在视频按 token 计费模式下的
// "分辨率档位 → 每百万 token 单价（美元）"映射。
// 返回的是拷贝，调用方不应修改。参考视频变体的价格见 GetBillingTokenPricesRef。
func GetBillingTokenPrices(model string) map[string]float64 {
	return copyPriceTable(billingSetting.BillingTokenPrice[model])
}

// GetBillingTokenPricesRef 返回模型在"请求带参考视频输入"时的每百万 token 单价表。
func GetBillingTokenPricesRef(model string) map[string]float64 {
	return copyPriceTable(billingSetting.BillingTokenPriceRef[model])
}

// GetBillingTokenPrice 解析模型在指定分辨率下的每百万 token 单价（美元）。
// 解析优先级：精确档位（参考视频请求先查参考视频表）> default > 已配置档位中的最小值；
// 均未配置时返回 false。第二个返回值是命中的档位键，供日志说明实际使用的是哪一档价格。
func GetBillingTokenPrice(model, rawResolution string, hasRefVideo bool) (float64, string, bool) {
	return resolveBillingPrice(
		GetBillingTokenPrices(model),
		GetBillingTokenPricesRef(model),
		rawResolution,
		hasRefVideo,
	)
}

func GetBillingTokenPriceCopy() map[string]map[string]float64 {
	return copyPriceTableMap(billingSetting.BillingTokenPrice)
}

// GetBillingTokenPriceRefCopy 返回参考视频 token 单价的深拷贝。
func GetBillingTokenPriceRefCopy() map[string]map[string]float64 {
	return copyPriceTableMap(billingSetting.BillingTokenPriceRef)
}

func GetPricingSyncData(base map[string]any) map[string]any {
	extra := make(map[string]any, 6)
	if modes := GetBillingModeCopy(); len(modes) > 0 {
		extra[BillingModeField] = modes
	}
	if exprs := GetBillingExprCopy(); len(exprs) > 0 {
		extra[BillingExprField] = exprs
	}
	if prices := GetBillingDurationPriceCopy(); len(prices) > 0 {
		extra[BillingDurationPriceField] = prices
	}
	if prices := GetBillingTokenPriceCopy(); len(prices) > 0 {
		extra[BillingTokenPriceField] = prices
	}
	if prices := GetBillingDurationPriceRefCopy(); len(prices) > 0 {
		extra[BillingDurationPriceRefField] = prices
	}
	if prices := GetBillingTokenPriceRefCopy(); len(prices) > 0 {
		extra[BillingTokenPriceRefField] = prices
	}
	return lo.Assign(base, extra)
}

// ---------------------------------------------------------------------------
// Smoke test (called externally for validation before save)
// ---------------------------------------------------------------------------

func SmokeTestExpr(exprStr string) error {
	return smokeTestExpr(exprStr)
}

func smokeTestExpr(exprStr string) error {
	vectors := []billingexpr.TokenParams{
		{P: 0, C: 0, Len: 0},
		{P: 1000, C: 1000, Len: 1000},
		{P: 100000, C: 100000, Len: 100000},
		{P: 1000000, C: 1000000, Len: 1000000},
	}
	requests := []billingexpr.RequestInput{
		{},
		{
			Headers: map[string]string{
				"anthropic-beta": "fast-mode-2026-02-01",
			},
			Body: []byte(`{"service_tier":"fast","stream_options":{"include_usage":true},"messages":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21]}`),
		},
	}

	for _, v := range vectors {
		for _, request := range requests {
			result, _, err := billingexpr.RunExprWithRequest(exprStr, v, request)
			if err != nil {
				return fmt.Errorf("vector {p=%g, c=%g}: run failed: %w", v.P, v.C, err)
			}
			if result < 0 {
				return fmt.Errorf("vector {p=%g, c=%g}: result %f < 0", v.P, v.C, result)
			}
		}
	}
	return nil
}
