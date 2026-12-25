package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The customer financial-details page reads BalanceLedger. Before this, a
// top-up only incremented users.quota, so a customer who had paid still saw an
// empty ledger and could not reconcile a payment against its consumption.
func TestPaidTopUpAppendsBalanceLedgerEntry(t *testing.T) {
	truncateTables(t)
	user := insertUserForPaymentGuardTest(t, 501, 0)
	insertTopUpForPaymentGuardTest(t, "ledger-topup-epay", 501, PaymentProviderEpay)

	alreadyDone, err := RechargeEpay("ledger-topup-epay", "alipay", "127.0.0.1")
	require.NoError(t, err)
	require.False(t, alreadyDone)

	require.Equal(t, 1000000, getUserQuotaForPaymentGuardTest(t, user.Id))

	var ledger BalanceLedger
	require.NoError(t, DB.Where("reference_type = ? AND reference_id = ?", "topup", GetTopUpByTradeNo("ledger-topup-epay").Id).
		First(&ledger).Error)
	assert.Equal(t, LedgerEntryTopUp, ledger.EntryType)
	assert.Equal(t, WalletCreditSourcePayment, ledger.FundingSource)
	assert.Equal(t, 1000000, ledger.Amount)
	assert.True(t, ledger.BalanceSnapshotAvailable)
	assert.Equal(t, 0, ledger.BalanceBefore)
	assert.Equal(t, 1000000, ledger.BalanceAfter)
	assert.Equal(t, 0, ledger.FrozenBefore)
}

// A retried payment callback must not post the same credit twice: the credit
// itself is idempotent, so the ledger row has to be as well.
func TestRepeatedTopUpCallbackDoesNotDuplicateLedgerEntry(t *testing.T) {
	truncateTables(t)
	insertUserForPaymentGuardTest(t, 502, 0)
	insertTopUpForPaymentGuardTest(t, "ledger-topup-repeat", 502, PaymentProviderEpay)

	_, err := RechargeEpay("ledger-topup-repeat", "alipay", "127.0.0.1")
	require.NoError(t, err)
	alreadyDone, err := RechargeEpay("ledger-topup-repeat", "alipay", "127.0.0.1")
	require.NoError(t, err)
	require.True(t, alreadyDone)

	var count int64
	require.NoError(t, DB.Model(&BalanceLedger{}).Where("user_id = ?", 502).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

// A redemption code is a paid credit as well, so it must appear in the ledger
// alongside online payments.
func TestRedemptionCodeAppendsBalanceLedgerEntry(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&Redemption{}))
	user := insertUserForPaymentGuardTest(t, 503, 0)
	code := &Redemption{
		UserId: user.Id, Key: "ledger-redeem-code-0001",
		Status: common.RedemptionCodeStatusEnabled, Name: "ledger probe", Quota: 400000,
	}
	require.NoError(t, DB.Create(code).Error)

	credited, err := Redeem(code.Key, user.Id)
	require.NoError(t, err)
	assert.Equal(t, 400000, credited)

	var ledger BalanceLedger
	require.NoError(t, DB.Where("reference_type = ? AND reference_id = ?", "redemption", code.Id).First(&ledger).Error)
	assert.Equal(t, LedgerEntryTopUp, ledger.EntryType)
	assert.Equal(t, WalletCreditSourceRedemptionCode, ledger.FundingSource)
	assert.Equal(t, 0, ledger.BalanceBefore)
	assert.Equal(t, 400000, ledger.BalanceAfter)
}

// A company reuses its owner's wallet, so a paid credit must be attributed to
// that enterprise: the company ledger filters by company_id.
func TestTopUpLedgerEntryIsAttributedToTheOwnerCompany(t *testing.T) {
	truncateTables(t)
	user := insertUserForPaymentGuardTest(t, 504, 0)
	company := &Company{Name: "Ledger Attribution Co", OwnerUserId: user.Id}
	require.NoError(t, DB.Create(company).Error)
	insertTopUpForPaymentGuardTest(t, "ledger-topup-company", user.Id, PaymentProviderEpay)

	_, err := RechargeEpay("ledger-topup-company", "alipay", "127.0.0.1")
	require.NoError(t, err)

	var ledger BalanceLedger
	require.NoError(t, DB.Where("user_id = ?", user.Id).First(&ledger).Error)
	assert.Equal(t, company.Id, ledger.CompanyId)
}

// A redemption code is a wallet credit, so it has to respect the same int32
// ceiling as a payment. A bare `quota + ?` would wrap and turn a credit into a
// charge.
func TestRedeemRejectsWalletOverflow(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&Redemption{}))
	user := insertUserForPaymentGuardTest(t, 506, 1000)
	code := &Redemption{
		UserId: user.Id, Key: "ledger-redeem-overflow-0001",
		Status: common.RedemptionCodeStatusEnabled, Name: "overflow", Quota: common.MaxQuota,
	}
	require.NoError(t, DB.Create(code).Error)

	_, err := Redeem(code.Key, user.Id)
	require.Error(t, err)

	assert.Equal(t, 1000, getUserQuotaForPaymentGuardTest(t, user.Id), "wallet must not wrap around")
	var reloaded Redemption
	require.NoError(t, DB.First(&reloaded, code.Id).Error)
	assert.Equal(t, common.RedemptionCodeStatusEnabled, reloaded.Status, "a refused credit must not consume the code")
	var ledgerCount int64
	require.NoError(t, DB.Model(&BalanceLedger{}).Where("reference_type = ?", "redemption").Count(&ledgerCount).Error)
	assert.Zero(t, ledgerCount)
}

// A code worth nothing or less must never debit the wallet while still being
// marked used.
func TestRedeemRejectsNonPositiveCodeQuota(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&Redemption{}))
	user := insertUserForPaymentGuardTest(t, 507, 4000)
	code := &Redemption{
		UserId: user.Id, Key: "ledger-redeem-negative-0001",
		Status: common.RedemptionCodeStatusEnabled, Name: "negative", Quota: -2500,
	}
	require.NoError(t, DB.Create(code).Error)

	_, err := Redeem(code.Key, user.Id)
	require.Error(t, err)
	assert.Equal(t, 4000, getUserQuotaForPaymentGuardTest(t, user.Id))
	var reloaded Redemption
	require.NoError(t, DB.First(&reloaded, code.Id).Error)
	assert.Equal(t, common.RedemptionCodeStatusEnabled, reloaded.Status)
}
