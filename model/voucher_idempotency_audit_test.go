package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Refunding the same failed request twice must not credit the pool twice.
func TestRefundVoucherIsIdempotent(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-double-refund", 400)
	require.NoError(t, err)

	require.NoError(t, RefundVoucher("req-double-refund"))
	require.NoError(t, RefundVoucher("req-double-refund"))

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, 1000, balance.RemainingQuota, "a repeated refund must not exceed the granted amount")
	assert.Zero(t, balance.UsedQuota)
}

// The orphan scan must not refund a hold that a normal refund already released.
func TestOrphanCompensationDoesNotDoubleRefund(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-orphan-double", 400)
	require.NoError(t, err)
	require.NoError(t, RefundVoucher("req-orphan-double"))

	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).
		Model(&VoucherRedemption{}).
		Where("request_id = ?", "req-orphan-double").
		Update("created_at", 1).Error)

	_, err = CompensateOrphanVoucherReservations(1800)
	require.NoError(t, err)

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, 1000, balance.RemainingQuota, "orphan scan must not refund an already refunded hold")
}

// A settlement that exceeds the still-held balance must only spend what survived
// an earlier partial release.
func TestSettleVoucherTopsUpOnlyTheNetHold(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-net-hold", 400)
	require.NoError(t, err)
	require.NoError(t, RefundVoucher("req-net-hold"))

	// The upstream request still finishes successfully with 300 actual usage.
	share, err := SettleVoucher(company.OwnerUserId, company.Id, "req-net-hold", 300)
	require.NoError(t, err)

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, share, 1000-balance.RemainingQuota,
		"settle share %d must match the pool deduction", share)
	assert.Greater(t, share, 0, "the pool must cover the settled charge")
}
