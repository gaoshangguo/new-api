package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The review queue must find an old pending request even when newer decided rows
// outnumber one page. This is the regression the audit found.
func TestPendingQueueStatusFilterFindsOlderPendingRequest(t *testing.T) {
	db := setupSalesMemberTestDB(t)
	owner := createSalesMemberTestUser(t, db, 71, "queue-owner", "")
	company := &model.Company{Name: "Queue Co", OwnerUserId: owner.Id}
	require.NoError(t, db.Create(company).Error)

	require.NoError(t, db.Create(&model.ManualCreditRequest{
		CompanyId: company.Id, UserId: owner.Id, EntryType: model.LedgerEntryManualCredit,
		Amount: 10, ExternalReference: "queue-old-pending", Reason: "r", Note: "n",
		Status: model.ManualAdjustmentStatusPending, CreatedBy: 1,
	}).Error)
	for i := 0; i < 12; i++ {
		require.NoError(t, db.Create(&model.ManualCreditRequest{
			CompanyId: company.Id, UserId: owner.Id, EntryType: model.LedgerEntryManualCredit,
			Amount: 10, ExternalReference: fmt.Sprintf("queue-decided-%d", i), Reason: "r", Note: "n",
			Status: model.ManualAdjustmentStatusApproved, CreatedBy: 1, ApprovedBy: 2,
		}).Error)
	}

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/business/finance/manual-credits?status=pending,pending_escalation", nil)
	ctx.Set("id", 1)
	ctx.Set("role", 100)
	ListManualCreditRequests(ctx)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()
	assert.Contains(t, body, "queue-old-pending", body)
	assert.Contains(t, body, `"total":1`, body)
	assert.NotContains(t, body, "queue-decided-0", body)
}

// A comma list must not leak decided rows into the queue when only one status is
// requested, and history must still be able to ask for everything.
func TestManualCreditStatusFilterAcceptsListAndAll(t *testing.T) {
	db := setupSalesMemberTestDB(t)
	owner := createSalesMemberTestUser(t, db, 72, "queue-all-owner", "")
	company := &model.Company{Name: "Queue All Co", OwnerUserId: owner.Id}
	require.NoError(t, db.Create(company).Error)
	for _, status := range []string{
		model.ManualAdjustmentStatusPending,
		model.ManualAdjustmentStatusEscalated,
		model.ManualAdjustmentStatusApproved,
	} {
		require.NoError(t, db.Create(&model.ManualCreditRequest{
			CompanyId: company.Id, UserId: owner.Id, EntryType: model.LedgerEntryManualCredit,
			Amount: 10, ExternalReference: "status-" + status, Reason: "r", Note: "n",
			Status: status, CreatedBy: 1,
		}).Error)
	}

	fetch := func(query string) string {
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/business/finance/manual-credits"+query, nil)
		ctx.Set("id", 1)
		ctx.Set("role", 100)
		ListManualCreditRequests(ctx)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return rec.Body.String()
	}

	openOnly := fetch("?status=pending,pending_escalation")
	assert.Contains(t, openOnly, `"total":2`, openOnly)
	assert.NotContains(t, openOnly, "status-approved")

	all := fetch("")
	assert.Contains(t, all, `"total":3`, all)
}
