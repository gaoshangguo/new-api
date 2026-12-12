package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// If voucher settlement cannot run, the settled share stays zero. The
// pre-consume hold is only a reporting fallback for direct PostConsumeQuota
// paths, which charge the full amount in cash, so the cash figure stays correct.
func TestVoucherShareFallsBackToHoldOnlyForReporting(t *testing.T) {
	info := &relaycommon.RelayInfo{
		UserId:                  1,
		VoucherCompanyId:        9,
		VoucherPreConsumedQuota: 300,
		VoucherSettledQuota:     0,
	}

	// The fallback exists so the consume log can still show the split.
	assert.Equal(t, 300, VoucherShareOf(info, 500))
}

// A settled voucher share is capped by the actual charge.
func TestVoucherShareIsClampedToActualQuota(t *testing.T) {
	info := &relaycommon.RelayInfo{VoucherSettledQuota: 900}
	assert.Equal(t, 400, VoucherShareOf(info, 400))
}

// The feature flag must disable voucher participation without touching data.
func TestVoucherFeatureFlagDisablesReserve(t *testing.T) {
	require.NoError(t, model.DB.AutoMigrate(&model.VoucherGrant{}, &model.UserVoucher{}, &model.VoucherRedemption{}))
	t.Setenv("VOUCHER_ENABLED", "false")

	info := &relaycommon.RelayInfo{UserId: 1, VoucherCompanyId: 9}
	reserved := ReserveVoucherQuota(nil, info, "req-flag-off", 500)
	assert.Zero(t, reserved, "a disabled feature must not reserve vouchers")

	var count int64
	require.NoError(t, model.DB.Model(&model.VoucherRedemption{}).
		Where("request_id = ?", "req-flag-off").Count(&count).Error)
	assert.Zero(t, count)
}

// guard so unused imports stay honest if the test set changes
var _ = gorm.ErrRecordNotFound
var _ = common.GetTimestamp
