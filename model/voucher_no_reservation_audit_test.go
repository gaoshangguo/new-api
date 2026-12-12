package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A request that never reserved a voucher must never spend one at settlement:
// VOUCHER_ENABLED=false leaves pre-consume untouched, and any settlement-time
// purchase would silently bypass the flag and discount a cash-paying customer.
func TestSettleVoucherWithoutReservationNeverSpends(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	share, err := SettleVoucher(company.OwnerUserId, company.Id, "req-never-reserved", 400)
	require.NoError(t, err)
	assert.Zero(t, share, "settlement must not buy vouchers that were never reserved")

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, 1000, balance.RemainingQuota)
}
