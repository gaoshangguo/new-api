package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Finance can void an unused batch at any moment, including while a request
// still holds quota on it. The hold was taken from that batch, so the revoke must
// not count the already-held quota as "unused": voiding it would let the request's
// later refund credit quota that finance already wrote off, and the revoke row
// would not match the batch's real balance.
func TestRevokeRespectsOutstandingHold(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-revoke-midflight", 400)
	require.NoError(t, err)

	revoked, err := RevokeUserVoucher(voucher.Id, "contract cancelled mid-flight", approver)
	require.NoError(t, err)

	// The batch had 600 free and 400 held. Only the free part may be written off.
	assert.Equal(t, UserVoucherStatusRevoked, revoked.Status)

	var revokeRows []VoucherRedemption
	require.NoError(t, DB.Where("user_voucher_id = ? AND entry_type = ?", voucher.Id, VoucherRedemptionRevoke).
		Find(&revokeRows).Error)
	require.Len(t, revokeRows, 1)
	assert.Equal(t, -600, revokeRows[0].Quota,
		"only the unheld balance may be revoked; the held part belongs to an in-flight request")

	// Now the request fails and its hold returns. The batch stays revoked, so the
	// returned quota is not spendable, and the pool must not report it as money
	// the enterprise still consumes.
	require.NoError(t, RefundVoucher("req-revoke-midflight"))

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, UserVoucherStatusRevoked, balance.Status, "a refund must not resurrect a revoked batch")

	consumed, err := VoucherConsumedQuotaByCompany(company.Id, 0, 0)
	require.NoError(t, err)
	assert.Zero(t, consumed, "a fully refunded hold leaves no consumed voucher quota")
}
