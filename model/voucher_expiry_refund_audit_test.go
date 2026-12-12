package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A batch can expire while a request still holds quota on it. If that request
// then fails, the hold is refunded onto an already-expired batch. The refunded
// quota must stay visible as expired (it will never be spendable), not be
// silently reported as an available balance.
func TestRefundOntoExpiredVoucherStaysUnavailable(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-expire-refund", 400)
	require.NoError(t, err)

	// The batch expires while the request is still in flight.
	require.NoError(t, DB.Model(&UserVoucher{}).Where("id = ?", voucher.Id).
		Update("expires_at", common.GetTimestamp()-10).Error)
	_, err = ExpireUserVouchers(common.GetTimestamp())
	require.NoError(t, err)

	// The request then fails and its hold is returned.
	require.NoError(t, RefundVoucher("req-expire-refund"))

	summary, err := GetUserVoucherSummary(company.OwnerUserId)
	require.NoError(t, err)
	assert.Zero(t, summary.AvailableQuota, "an expired batch must never be advertised as available")

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, UserVoucherStatusExpired, balance.Status, "a refund must not resurrect an expired batch")

	// The refunded quota still has to be visible somewhere for reconciliation.
	assert.Equal(t, int64(1000), summary.ExpiredQuota)
}
