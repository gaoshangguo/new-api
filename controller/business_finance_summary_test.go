package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func callSalesSummary(t *testing.T, callerID, companyID int) map[string]interface{} {
	t.Helper()
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/business/sales/customers/1/summary", nil)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(companyID)}}
	ctx.Set("id", callerID)
	ctx.Set("username", "caller")
	ctx.Set("role", 1)
	GetSalesCustomerSummary(ctx)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Contains(t, body, `"success":true`, body)
	return decodeBody(t, body)
}

func decodeBody(t *testing.T, body string) map[string]interface{} {
	t.Helper()
	var payload map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(body, &payload))
	data, ok := payload["data"].(map[string]interface{})
	require.True(t, ok, body)
	return data
}

// A single-enterprise wallet can be reported: the sales user sees the amount and
// no reason code.
func TestSalesSummaryReportsBalanceForSingleEnterprise(t *testing.T) {
	db := setupSalesMemberTestDB(t)
	sales := createSalesMemberTestUser(t, db, 60, "summary-sales", authz.BusinessRoleSalesSupervisor)
	owner := createSalesMemberTestUser(t, db, 61, "summary-owner", "")
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", owner.Id).Update("quota", 1234).Error)
	company := &model.Company{Name: "Summary Co", OwnerUserId: owner.Id}
	require.NoError(t, db.Create(company).Error)
	_, err := model.AssignCustomer(company.Id, sales.Id, "handoff", model.BusinessActor{
		UserId: 1, Username: "root", RoleSnapshot: "system:100", IP: "127.0.0.1",
	})
	require.NoError(t, err)

	data := callSalesSummary(t, sales.Id, company.Id)
	assert.Equal(t, true, data["balance_available"])
	assert.EqualValues(t, 1234, data["balance"])
	assert.Equal(t, "", data["balance_unavailable_reason"])
}

// A wallet shared by two enterprises cannot be reported per customer, so the
// amount is withheld AND the reason is returned: a bare dash would look like a
// failed request instead of a deliberate restriction.
func TestSalesSummaryWithholdsBalanceAndNamesTheReasonForSharedWallet(t *testing.T) {
	db := setupSalesMemberTestDB(t)
	sales := createSalesMemberTestUser(t, db, 62, "shared-sales", authz.BusinessRolePlatformManager)
	owner := createSalesMemberTestUser(t, db, 63, "shared-owner", "")
	company := &model.Company{Name: "Shared One", OwnerUserId: owner.Id}
	require.NoError(t, db.Create(company).Error)
	// Only legacy data can reach this state; creation enforces one enterprise per
	// owner, so the fixture writes the second row directly.
	require.NoError(t, db.Create(&model.Company{Name: "Shared Two", OwnerUserId: owner.Id}).Error)
	_, err := model.AssignCustomer(company.Id, sales.Id, "handoff", model.BusinessActor{
		UserId: 1, Username: "root", RoleSnapshot: "system:100", IP: "127.0.0.1",
	})
	require.NoError(t, err)

	data := callSalesSummary(t, sales.Id, company.Id)
	assert.Equal(t, false, data["balance_available"])
	assert.Nil(t, data["balance"])
	assert.Equal(t, model.CompanySalesBalanceMultipleEnterprises, data["balance_unavailable_reason"])
	// A low-balance alert must not fire from an unknown balance either.
	alerts, ok := data["alerts"].(map[string]interface{})
	require.True(t, ok)
	assert.EqualValues(t, 0, alerts["low_balance_project_count"])
}

// A finance user resolves a budget exception through the API, and the list keeps
// it visible only when resolved rows are requested.
func TestBudgetReconciliationListAndResolve(t *testing.T) {
	db := setupSalesMemberTestDB(t)
	_ = db
	owner := createSalesMemberTestUser(t, db, 64, "budget-owner", "")
	company := &model.Company{Name: "Budget Co", OwnerUserId: owner.Id}
	require.NoError(t, db.Create(company).Error)
	project := &model.BusinessProject{CompanyId: company.Id, Name: "Capped", OwnerUserId: owner.Id, Status: model.BusinessProjectStatusEnabled, BudgetQuota: 100}
	require.NoError(t, db.Create(project).Error)
	reservation := &model.BusinessProjectBudgetReservation{
		ProjectId: project.Id, RequestId: "req-budget-1", UserId: owner.Id,
		ReservedQuota: 10, Status: model.ProjectBudgetReservationStatusOverBudgetPendingReconcile,
	}
	require.NoError(t, db.Create(reservation).Error)

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/business/finance/budget-reconciliations?project_id="+strconv.Itoa(project.Id), nil)
	ctx.Set("id", 1)
	ctx.Set("role", 100)
	ListBusinessProjectBudgetReconciliations(ctx)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()
	// The customer and project names come from the joined view: a reviewer must not
	// have to look up numeric ids in another screen.
	assert.Contains(t, body, "Budget Co")
	assert.Contains(t, body, "Capped")
	assert.Contains(t, body, "req-budget-1")

	// The other finance tabs filter by enterprise, so this one must honour it too;
	// the reservation row itself only carries the project id.
	rec = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/business/finance/budget-reconciliations?company_id="+strconv.Itoa(company.Id+1), nil)
	ctx.Set("id", 1)
	ctx.Set("role", 100)
	ListBusinessProjectBudgetReconciliations(ctx)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"total":0`, rec.Body.String())

	rec = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/business/finance/budget-reconciliations?company_id="+strconv.Itoa(company.Id), nil)
	ctx.Set("id", 1)
	ctx.Set("role", 100)
	ListBusinessProjectBudgetReconciliations(ctx)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"total":1`, rec.Body.String())

	rec = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/business/finance/budget-reconciliations/1/resolve", strings.NewReader(`{"reason":"raised the cap"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(reservation.Id)}}
	ctx.Set("id", 1)
	ctx.Set("username", "root")
	ctx.Set("role", 100)
	ReconcileBusinessProjectBudgetReservation(ctx)
	require.Contains(t, rec.Body.String(), `"success":true`, rec.Body.String())

	var stored model.BusinessProjectBudgetReservation
	require.NoError(t, db.First(&stored, reservation.Id).Error)
	assert.Equal(t, "reconciled", stored.Status)
}

// An empty reason must be rejected: the resolution is written to the immutable
// audit trail and has to explain itself.
func TestBudgetReconciliationRequiresReason(t *testing.T) {
	db := setupSalesMemberTestDB(t)
	owner := createSalesMemberTestUser(t, db, 65, "budget-reason-owner", "")
	company := &model.Company{Name: "Budget Reason Co", OwnerUserId: owner.Id}
	require.NoError(t, db.Create(company).Error)
	project := &model.BusinessProject{CompanyId: company.Id, Name: "Capped", OwnerUserId: owner.Id, Status: model.BusinessProjectStatusEnabled, BudgetQuota: 100}
	require.NoError(t, db.Create(project).Error)
	reservation := &model.BusinessProjectBudgetReservation{
		ProjectId: project.Id, RequestId: "req-budget-2", UserId: owner.Id,
		ReservedQuota: 10, Status: model.ProjectBudgetReservationStatusOverBudgetPendingReconcile,
	}
	require.NoError(t, db.Create(reservation).Error)

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/business/finance/budget-reconciliations/1/resolve", strings.NewReader(`{"reason":"  "}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(reservation.Id)}}
	ctx.Set("id", 1)
	ctx.Set("username", "root")
	ctx.Set("role", 100)
	ReconcileBusinessProjectBudgetReservation(ctx)
	assert.Contains(t, rec.Body.String(), "success")
	assert.Contains(t, rec.Body.String(), "false")

	var stored model.BusinessProjectBudgetReservation
	require.NoError(t, db.First(&stored, reservation.Id).Error)
	assert.Equal(t, model.ProjectBudgetReservationStatusOverBudgetPendingReconcile, stored.Status)
}
