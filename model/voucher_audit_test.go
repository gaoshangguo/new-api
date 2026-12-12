package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A voucher refund restores the pool, but the reserve rows stay in the append-only
// ledger. A later settlement for the same request must not treat those refunded
// rows as an existing hold, or the customer is covered without the pool paying.
func TestSettleAfterRefundDoesNotLeakVoucherQuota(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	reserved, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-refund-then-settle", 400)
	require.NoError(t, err)
	require.Equal(t, 400, reserved)

	require.NoError(t, RefundVoucher("req-refund-then-settle"))
	afterRefund, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	require.Equal(t, 1000, afterRefund.RemainingQuota)

	// The request completes after the hold was released: the pool must pay.
	share, err := SettleVoucher(company.OwnerUserId, company.Id, "req-refund-then-settle", 400)
	require.NoError(t, err)

	final, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, share, 1000-final.RemainingQuota,
		"voucher share %d must equal the quota actually removed from the pool", share)
}

// A replayed reserve after a refund must not report a phantom hold, otherwise the
// caller under-charges cash for a request nothing is covering.
func TestReserveReplayAfterRefundIsNotAPhantomHold(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-replay-after-refund", 400)
	require.NoError(t, err)
	require.NoError(t, RefundVoucher("req-replay-after-refund"))

	replayed, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-replay-after-refund", 400)
	require.NoError(t, err)

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, replayed, 1000-balance.RemainingQuota,
		"reported hold %d must equal the quota actually held", replayed)
}

// Revoking unused quota must not change the "voucher consumed" figure the
// statement reconciliation compares against consumption rows.
func TestRevokeDoesNotReduceConsumedVoucherQuota(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-revoke-consume", 400)
	require.NoError(t, err)
	_, err = SettleVoucher(company.OwnerUserId, company.Id, "req-revoke-consume", 400)
	require.NoError(t, err)

	consumedBefore, err := VoucherConsumedQuotaByCompany(company.Id, 0, 0)
	require.NoError(t, err)
	require.Equal(t, int64(400), consumedBefore)

	_, err = RevokeUserVoucher(voucher.Id, "customer contract cancelled", approver)
	require.NoError(t, err)

	consumedAfter, err := VoucherConsumedQuotaByCompany(company.Id, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, consumedBefore, consumedAfter,
		"revoking unspent quota must not change already-consumed voucher quota")
}
