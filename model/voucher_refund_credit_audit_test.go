package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Revoking closes the batch for future spending but keeps its remaining balance
// on the row for audit. A hold taken before the revoke must therefore still be
// returnable: the quota was never spent, and losing it would let finance write off
// money that later turns out to be unspent.
func TestRefundAfterRevokeRestoresHeldQuota(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-revoked-refund-ok", 400)
	require.NoError(t, err)

	_, err = RevokeUserVoucher(voucher.Id, "contract cancelled", approver)
	require.NoError(t, err)

	revoked, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	require.Equal(t, UserVoucherStatusRevoked, revoked.Status)
	require.Equal(t, 600, revoked.RemainingQuota, "the held part is not written off")

	require.NoError(t, RefundVoucher("req-revoked-refund-ok"))

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, 1000, balance.RemainingQuota,
		"the returned hold must restore the batch balance")
	assert.Zero(t, balance.UsedQuota)
	assert.Equal(t, UserVoucherStatusRevoked, balance.Status,
		"a refund must not reopen a revoked batch for spending")

	// Revoked quota is never spendable, so no reservation may draw on it.
	reserved, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-after-revoke", 500)
	require.NoError(t, err)
	assert.Zero(t, reserved)
}
