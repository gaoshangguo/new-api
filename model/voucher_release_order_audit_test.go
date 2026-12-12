package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createApprovedVoucherWithExpiry issues a batch with an explicit expiry so a
// test can make a later-created batch expire sooner than an earlier one.
func createApprovedVoucherWithExpiry(t *testing.T, entry, approver BusinessActor, company *Company, quota int, expiresAt int64) *UserVoucher {
	t.Helper()
	grant := &VoucherGrant{
		CompanyId:         company.Id,
		BeneficiaryUserId: company.OwnerUserId,
		InputAmount:       decimal.NewFromFloat(float64(quota) / common.QuotaPerUnit),
		Currency:          "USD",
		ExternalReference: "rebate-" + common.GetUUID(),
		Reason:            "monthly offline rebate",
		ExpiresAt:         expiresAt,
		CreatedBy:         entry.UserId,
	}
	require.NoError(t, CreateVoucherGrant(grant, entry))
	voucher, err := ApproveVoucherGrant(grant.Id, approver)
	require.NoError(t, err)
	return voucher
}

// Creation order must not decide release order. A rebate issued later can expire
// sooner, so its voucher id is larger while it is reserved first. Releasing by
// voucher id (ascending, then reversed) would hand the excess to the batch that
// expires first and strand the later one, contradicting the "expiring first"
// promise the customer sees. Release must walk the reservation order instead.
func TestReleaseOrderFollowsReservationNotVoucherId(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)

	// Created first (smaller id), but expires last.
	lateExpiring := createApprovedVoucherWithExpiry(t, entry, approver, company, 500, voucherFixtureExpiry(24*30))
	// Created second (larger id), but expires first, so it is reserved first.
	earlyExpiring := createApprovedVoucherWithExpiry(t, entry, approver, company, 400, voucherFixtureExpiry(24))
	require.Greater(t, earlyExpiring.Id, lateExpiring.Id,
		"fixture requires the soonest-expiring batch to have the larger voucher id")

	_, allocations, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-release-order", 700)
	require.NoError(t, err)
	require.Len(t, allocations, 2)
	assert.Equal(t, earlyExpiring.Id, allocations[0].UserVoucherId, "earliest expiry must be reserved first")
	assert.Equal(t, 400, allocations[0].Quota)
	assert.Equal(t, lateExpiring.Id, allocations[1].UserVoucherId)
	assert.Equal(t, 300, allocations[1].Quota)

	// Only 300 of the 700 hold is used, so 400 must be released.
	share, err := SettleVoucher(company.OwnerUserId, company.Id, "req-release-order", 300)
	require.NoError(t, err)
	assert.Equal(t, 300, share)

	earlyAfter, err := GetVoucherBalanceOfBatch(earlyExpiring.Id)
	require.NoError(t, err)
	assert.Equal(t, 100, earlyAfter.RemainingQuota,
		"the soonest-expiring batch keeps the charge; only its unused part returns")
	assert.Equal(t, 300, earlyAfter.UsedQuota)

	lateAfter, err := GetVoucherBalanceOfBatch(lateExpiring.Id)
	require.NoError(t, err)
	assert.Equal(t, 500, lateAfter.RemainingQuota,
		"the batch reserved last is released first, so it ends fully unspent")
	assert.Zero(t, lateAfter.UsedQuota)
}
