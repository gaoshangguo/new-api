package operation_setting

import "github.com/QuantumNous/new-api/setting/config"

// 额度展示类型
const (
	QuotaDisplayTypeUSD    = "USD"
	QuotaDisplayTypeCNY    = "CNY"
	QuotaDisplayTypeTokens = "TOKENS"
	QuotaDisplayTypeCustom = "CUSTOM"

	// DefaultQuotaDisplayType is the platform billing currency. The console,
	// project budgets, vouchers and statements all price in renminbi, so a fresh
	// installation and the legacy DisplayInCurrencyEnabled toggle must both
	// resolve to CNY instead of dollars.
	DefaultQuotaDisplayType = QuotaDisplayTypeCNY
)

type GeneralSetting struct {
	DocsLink            string `json:"docs_link"`
	PingIntervalEnabled bool   `json:"ping_interval_enabled"`
	PingIntervalSeconds int    `json:"ping_interval_seconds"`
	// 当前站点额度展示类型：USD / CNY / TOKENS
	QuotaDisplayType string `json:"quota_display_type"`
	// 自定义货币符号，用于 CUSTOM 展示类型
	CustomCurrencySymbol string `json:"custom_currency_symbol"`
	// 自定义货币与美元汇率（1 USD = X Custom）
	CustomCurrencyExchangeRate float64 `json:"custom_currency_exchange_rate"`
	// 平台商务联系方式（P0-01）：展示在首页/页脚/状态接口。
	BusinessContactEmail  string `json:"business_contact_email"`
	BusinessContactPhone  string `json:"business_contact_phone"`
	BusinessContactWechat string `json:"business_contact_wechat"`
}

// 默认配置
//
// QuotaDisplayType defaults to CNY because the platform bills in renminbi:
// project budgets, vouchers and statements must render the same currency the
// business team invoices in. An installation that already stored its own
// general_setting.quota_display_type keeps that value, so this only changes the
// behaviour of a fresh or unconfigured console.
var generalSetting = GeneralSetting{
	DocsLink:                   "",
	PingIntervalEnabled:        false,
	PingIntervalSeconds:        60,
	QuotaDisplayType:           QuotaDisplayTypeCNY,
	CustomCurrencySymbol:       "¤",
	CustomCurrencyExchangeRate: 1.0,
}

func init() {
	// 注册到全局配置管理器
	config.GlobalConfig.Register("general_setting", &generalSetting)
}

func GetGeneralSetting() *GeneralSetting {
	return &generalSetting
}

// IsCurrencyDisplay 是否以货币形式展示（美元或人民币）
func IsCurrencyDisplay() bool {
	return generalSetting.QuotaDisplayType != QuotaDisplayTypeTokens
}

// IsCNYDisplay 是否以人民币展示
func IsCNYDisplay() bool {
	return generalSetting.QuotaDisplayType == QuotaDisplayTypeCNY
}

// GetQuotaDisplayType 返回额度展示类型
func GetQuotaDisplayType() string {
	return generalSetting.QuotaDisplayType
}

// GetDisplayCurrencyCode 返回控制台展示额度所用的货币代码。
// TOKENS 不是货币，因此回落到 USD，使换算逻辑始终有一个确定的货币基准。
func GetDisplayCurrencyCode() string {
	switch generalSetting.QuotaDisplayType {
	case QuotaDisplayTypeCNY:
		return QuotaDisplayTypeCNY
	case QuotaDisplayTypeCustom:
		// CUSTOM 是管理员自定义的货币（如积分），沿用配置的汇率换算。
		return QuotaDisplayTypeCustom
	default:
		return QuotaDisplayTypeUSD
	}
}

// GetCurrencySymbol 返回当前展示类型对应符号
func GetCurrencySymbol() string {
	switch generalSetting.QuotaDisplayType {
	case QuotaDisplayTypeUSD:
		return "$"
	case QuotaDisplayTypeCNY:
		return "¥"
	case QuotaDisplayTypeCustom:
		if generalSetting.CustomCurrencySymbol != "" {
			return generalSetting.CustomCurrencySymbol
		}
		return "¤"
	default:
		return ""
	}
}

// GetUsdToCurrencyRate 返回 1 USD = X <currency> 的 X（TOKENS 不适用）
func GetUsdToCurrencyRate(usdToCny float64) float64 {
	switch generalSetting.QuotaDisplayType {
	case QuotaDisplayTypeUSD:
		return 1
	case QuotaDisplayTypeCNY:
		return usdToCny
	case QuotaDisplayTypeCustom:
		if generalSetting.CustomCurrencyExchangeRate > 0 {
			return generalSetting.CustomCurrencyExchangeRate
		}
		return 1
	default:
		return 1
	}
}
