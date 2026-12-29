package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The sales ledger list must expose the movement and its balance, but never the
// accounting note, invoice fields or the operators: those belong to the finance
// workspace projection.
func TestSalesCustomerLedgerReturnsNarrowProjection(t *testing.T) {
	db := setupSalesMemberTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.CompanyMember{}))

	sales := createSalesMemberTestUser(t, db, 80, "narrow-sales", authz.BusinessRoleSalesSupervisor)
	owner := createSalesMemberTestUser(t, db, 81, "narrow-owner", "")
	company := &model.Company{Name: "Narrow Co", OwnerUserId: owner.Id}
	require.NoError(t, db.Create(company).Error)
	_, err := model.AssignCustomer(company.Id, sales.Id, "handoff", model.BusinessActor{
		UserId: 1, Username: "root", RoleSnapshot: "system:100", IP: "127.0.0.1",
	})
	require.NoError(t, err)

	require.NoError(t, db.Create(&model.BalanceLedger{
		CompanyId: company.Id, UserId: owner.Id, Amount: 500,
		BalanceSnapshotAvailable: true, BalanceBefore: 0, BalanceAfter: 500,
		EntryType: model.LedgerEntryManualCredit, ReferenceType: "admin_quota_adjustment", ReferenceId: 1,
		ExternalReference: "narrow-ext-1", Note: "secret internal note",
		InvoiceNumber: "INV-SECRET", ExternalFinanceReference: "FIN-SECRET",
		ReconciliationConclusion: "RECON-SECRET", CreatedBy: 7, ApprovedBy: 8,
	}).Error)

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/business/sales/customers/1/ledger", nil)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(company.Id)}}
	ctx.Set("id", sales.Id)
	ctx.Set("username", "narrow-sales")
	ctx.Set("role", 1)
	GetSalesCustomerLedger(ctx)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()

	assert.Contains(t, body, "narrow-ext-1")
	assert.Contains(t, body, `"amount":500`)
	assert.Contains(t, body, `"balance_after":500`)
	for _, leaked := range []string{"secret internal note", "INV-SECRET", "FIN-SECRET", "RECON-SECRET", `"created_by"`, `"approved_by"`, `"invoice_number"`} {
		assert.NotContains(t, body, leaked, "sales projection leaked %s", leaked)
	}
}

// The sales adjustment list must not carry the finance-only fields either: the
// same narrow-projection rule applies to the queue view, not just the ledger.
func TestSalesCustomerCreditsReturnNarrowProjection(t *testing.T) {
	db := setupSalesMemberTestDB(t)
	sales := createSalesMemberTestUser(t, db, 90, "credits-sales", authz.BusinessRoleSalesSupervisor)
	owner := createSalesMemberTestUser(t, db, 91, "credits-owner", "")
	company := &model.Company{Name: "Credits Co", OwnerUserId: owner.Id}
	require.NoError(t, db.Create(company).Error)
	_, err := model.AssignCustomer(company.Id, sales.Id, "handoff", model.BusinessActor{
		UserId: 1, Username: "root", RoleSnapshot: "system:100", IP: "127.0.0.1",
	})
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.ManualCreditRequest{
		CompanyId: company.Id, UserId: owner.Id, EntryType: model.LedgerEntryManualCredit,
		Amount: 300, ExternalReference: "credits-ext-1", Reason: "bank transfer",
		Note: "finance-only note", InvoiceNumber: "INV-HIDDEN",
		ExternalFinanceReference: "FIN-HIDDEN", ReconciliationConclusion: "RECON-HIDDEN",
		Status: model.ManualAdjustmentStatusPending, CreatedBy: 1,
	}).Error)

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/business/sales/customers/1/credits", nil)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(company.Id)}}
	ctx.Set("id", sales.Id)
	ctx.Set("username", "credits-sales")
	ctx.Set("role", 1)
	GetSalesCustomerCredits(ctx)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()

	assert.Contains(t, body, "credits-ext-1")
	assert.Contains(t, body, "bank transfer")
	assert.Contains(t, body, `"status":"pending"`)
	for _, leaked := range []string{"finance-only note", "INV-HIDDEN", "FIN-HIDDEN", "RECON-HIDDEN", `"note"`, `"invoice_number"`, `"created_by"`, `"approved_by"`} {
		assert.NotContains(t, body, leaked, "sales credit projection leaked %s", leaked)
	}
}
