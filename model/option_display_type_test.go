package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// DisplayInCurrencyEnabled is a deprecated second writer of the same runtime
// field as general_setting.quota_display_type. Both are separate rows whose
// read-back order the database does not define, so replaying the legacy row
// after the explicit one silently reverted an administrator's display type —
// and with it the billing currency of the whole platform — on some boots and on
// every periodic option sync. The explicit key must own the field.
func TestLoadOptionsKeepsExplicitDisplayTypeOverLegacyToggle(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Option{}))
	resetOptions(t)

	for name, rows := range map[string][]Option{
		"legacy first": {
			{Key: "DisplayInCurrencyEnabled", Value: "true"},
			{Key: "general_setting.quota_display_type", Value: operation_setting.QuotaDisplayTypeUSD},
		},
		"explicit first": {
			{Key: "general_setting.quota_display_type", Value: operation_setting.QuotaDisplayTypeUSD},
			{Key: "DisplayInCurrencyEnabled", Value: "true"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			resetOptions(t)
			for _, row := range rows {
				require.NoError(t, DB.Create(&row).Error)
			}

			operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.DefaultQuotaDisplayType
			loadOptionsFromDatabase()

			assert.Equal(t, operation_setting.QuotaDisplayTypeUSD,
				operation_setting.GetGeneralSetting().QuotaDisplayType,
				"an explicit display type must survive the legacy currency toggle in any row order")
			// The console still has to display the stored legacy value.
			assert.Equal(t, "true", common.OptionMap["DisplayInCurrencyEnabled"])
		})
	}
}

// Without an explicit display type the legacy toggle is the only signal, so a
// legacy-only installation must keep resolving currency on/off from it.
func TestLoadOptionsHonoursLegacyToggleWithoutExplicitDisplayType(t *testing.T) {
	require.NoError(t, DB.AutoMigrate(&Option{}))
	resetOptions(t)
	require.NoError(t, DB.Create(&Option{Key: "DisplayInCurrencyEnabled", Value: "true"}).Error)

	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeTokens
	loadOptionsFromDatabase()
	assert.Equal(t, operation_setting.DefaultQuotaDisplayType, operation_setting.GetGeneralSetting().QuotaDisplayType)

	require.NoError(t, DB.Model(&Option{}).Where("key = ?", "DisplayInCurrencyEnabled").Update("value", "false").Error)
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.DefaultQuotaDisplayType
	loadOptionsFromDatabase()
	assert.Equal(t, operation_setting.QuotaDisplayTypeTokens, operation_setting.GetGeneralSetting().QuotaDisplayType)
}

// resetOptions gives each case a fresh option table and in-memory option map,
// matching the state InitOptionMap plus the first load leaves behind.
func resetOptions(t *testing.T) {
	t.Helper()
	previousType := operation_setting.GetGeneralSetting().QuotaDisplayType
	t.Cleanup(func() {
		operation_setting.GetGeneralSetting().QuotaDisplayType = previousType
	})

	require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Where("1 = 1").Delete(&Option{}).Error)
	common.OptionMapRWMutex.Lock()
	common.OptionMap = map[string]string{}
	common.OptionMapRWMutex.Unlock()
}
