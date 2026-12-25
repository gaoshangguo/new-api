package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A customer can top up before the enterprise exists, so the credit is stored
// with company_id = 0. The business-workbench export filters by company_id, so
// those rows silently vanished and the export looked empty. Creating the
// enterprise must adopt the credit that already funded the wallet.
func TestCreateCompanyAdoptsUnattributedLedgerRows(t *testing.T) {
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&CompanyMember{}, &BusinessAuditEvent{}))
	user := insertUserForPaymentGuardTest(t, 601, 5000)
	require.NoError(t, DB.Create(&BalanceLedger{
		UserId:        user.Id,
		Amount:        5000,
		EntryType:     LedgerEntryTopUp,
		ReferenceType: "topup",
		ReferenceId:   1,
		FundingSource: WalletCreditSourcePayment,
	}).Error)
	require.NoError(t, DB.Create(&BalanceLedger{
		UserId:        user.Id,
		Amount:        2000,
		EntryType:     LedgerEntryManualCredit,
		ReferenceType: "manual_credit_request",
		ReferenceId:   1,
	}).Error)

	company := &Company{Name: "Adoption Co", OwnerUserId: user.Id}
	require.NoError(t, CreateCompany(company, BusinessActor{UserId: 1, Username: "root", RoleSnapshot: "system:100"}))

	var ledgers []BalanceLedger
	require.NoError(t, DB.Where("user_id = ?", user.Id).Find(&ledgers).Error)
	require.Len(t, ledgers, 2)
	for _, ledger := range ledgers {
		assert.Equal(t, company.Id, ledger.CompanyId)
		// Attribution must not rewrite the financial content of an entry.
		assert.NotZero(t, ledger.Amount)
	}
}

// The startup backfill repairs wallets whose enterprise already exists, e.g. a
// deployment that created the company before this fix shipped.
func TestBackfillBalanceLedgerCompanyAttributesExistingRows(t *testing.T) {
	truncateTables(t)
	user := insertUserForPaymentGuardTest(t, 602, 3000)
	company := &Company{Name: "Backfill Co", OwnerUserId: user.Id}
	require.NoError(t, DB.Create(company).Error)
	require.NoError(t, DB.Create(&BalanceLedger{
		UserId:        user.Id,
		Amount:        3000,
		EntryType:     LedgerEntryTopUp,
		ReferenceType: "topup",
		ReferenceId:   7,
	}).Error)

	require.NoError(t, backfillBalanceLedgerCompany())

	var ledger BalanceLedger
	require.NoError(t, DB.Where("user_id = ?", user.Id).First(&ledger).Error)
	assert.Equal(t, company.Id, ledger.CompanyId)

	// The predicate must be idempotent: a second run finds nothing to attribute
	// and never touches an already attributed row.
	require.NoError(t, backfillBalanceLedgerCompany())
	require.NoError(t, DB.Where("user_id = ?", user.Id).First(&ledger).Error)
	assert.Equal(t, company.Id, ledger.CompanyId)
}

// A personal wallet with no enterprise keeps company_id = 0, so the backfill
// cannot invent an attribution.
func TestBackfillBalanceLedgerCompanySkipsPersonalWallets(t *testing.T) {
	truncateTables(t)
	user := insertUserForPaymentGuardTest(t, 603, 1000)
	require.NoError(t, DB.Create(&BalanceLedger{
		UserId:        user.Id,
		Amount:        1000,
		EntryType:     LedgerEntryTopUp,
		ReferenceType: "topup",
		ReferenceId:   9,
	}).Error)

	require.NoError(t, backfillBalanceLedgerCompany())

	var ledger BalanceLedger
	require.NoError(t, DB.Where("user_id = ?", user.Id).First(&ledger).Error)
	assert.Zero(t, ledger.CompanyId)
}
