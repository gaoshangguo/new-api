package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupCompanyUpdateTest(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousRedis := common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.User{}, &model.Company{}, &model.BusinessProject{}, &model.BusinessAuditEvent{}, &model.Log{}, &model.CasbinRule{},
	))
	model.DB, model.LOG_DB = db, db
	common.RedisEnabled = false
	require.NoError(t, db.Create(&model.User{
		Id: 60, Username: "platform-operator", Password: "password",
		Role: common.RoleRootUser, Status: common.UserStatusEnabled, AffCode: "aff-operator",
	}).Error)
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.RedisEnabled = previousRedis
	})
	return db
}

func callUpdateCompany(t *testing.T, companyID int, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPut, "/api/business/companies/"+strconv.Itoa(companyID), strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(companyID)}}
	ctx.Set("id", 60)
	ctx.Set("username", "platform-operator")
	ctx.Set("role", common.RoleRootUser)
	UpdateCompany(ctx)
	return rec
}

func callUpdateProject(t *testing.T, projectID int, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPut, "/api/business/projects/"+strconv.Itoa(projectID), strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(projectID)}}
	ctx.Set("id", 60)
	ctx.Set("username", "platform-operator")
	ctx.Set("role", common.RoleRootUser)
	UpdateBusinessProject(ctx)
	return rec
}

// The console edit form only sends the six commercial profile fields. Those
// fields must not be read as "clear the rate limits": a routine rename used to
// reset every platform limit and wipe the contacts blob because the absent JSON
// keys decoded to zero values.
func TestUpdateCompanyKeepsPlatformControlsWhenFormOmitsThem(t *testing.T) {
	db := setupCompanyUpdateTest(t)
	company := &model.Company{
		Name:                  "Keep Controls Co",
		OwnerUserId:           60,
		RateLimitRPM:          120,
		RateLimitTPM:          250000,
		MaxConcurrentRequests: 6,
		Contacts:              `[{"name":"Platform contact","phone":"010-11110000"}]`,
	}
	require.NoError(t, db.Create(company).Error)

	rec := callUpdateCompany(t, company.Id, `{"name":"Keep Controls Co Renamed","credit_code":"91310000MA1FL00000",`+
		`"contact_name":"Alice","contact_email":"alice@example.com","contact_phone":"021-55550000",`+
		`"invoice_remark":"VAT special invoice"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"success":true`)

	var persisted model.Company
	require.NoError(t, db.First(&persisted, company.Id).Error)
	assert.Equal(t, "Keep Controls Co Renamed", persisted.Name)
	assert.Equal(t, "Alice", persisted.ContactName)
	assert.Equal(t, 120, persisted.RateLimitRPM)
	assert.EqualValues(t, 250000, persisted.RateLimitTPM)
	assert.Equal(t, 6, persisted.MaxConcurrentRequests)
	assert.Equal(t, `[{"name":"Platform contact","phone":"010-11110000"}]`, persisted.Contacts)
}

// Preserving an omitted limit must not block an operator from clearing it on
// purpose: an explicit 0 still means "no limit".
func TestUpdateCompanyAppliesExplicitlyClearedRateLimits(t *testing.T) {
	db := setupCompanyUpdateTest(t)
	company := &model.Company{
		Name: "Clear Limits Co", OwnerUserId: 60, RateLimitRPM: 120, RateLimitTPM: 250000, MaxConcurrentRequests: 6,
	}
	require.NoError(t, db.Create(company).Error)

	rec := callUpdateCompany(t, company.Id, `{"name":"Clear Limits Co","rate_limit_rpm":0,"rate_limit_tpm":0,"max_concurrent_requests":0}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var persisted model.Company
	require.NoError(t, db.First(&persisted, company.Id).Error)
	assert.Zero(t, persisted.RateLimitRPM)
	assert.Zero(t, persisted.RateLimitTPM)
	assert.Zero(t, persisted.MaxConcurrentRequests)
}

// Over-long profile values are rejected with a readable error instead of being
// stored truncated or rejected by the database.
func TestUpdateCompanyRejectsOversizedProfileFields(t *testing.T) {
	db := setupCompanyUpdateTest(t)
	company := &model.Company{Name: "Bounded Co", OwnerUserId: 60}
	require.NoError(t, db.Create(company).Error)

	rec := callUpdateCompany(t, company.Id, `{"name":"`+strings.Repeat("长", 129)+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"success":false`)
	assert.Contains(t, rec.Body.String(), "company name exceeds the length limit")

	rec = callUpdateCompany(t, company.Id, `{"name":"Bounded Co","contact_email":"not-an-email"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"success":false`)
	assert.Contains(t, rec.Body.String(), "not a valid email address")

	var persisted model.Company
	require.NoError(t, db.First(&persisted, company.Id).Error)
	assert.Equal(t, "Bounded Co", persisted.Name)
	assert.Empty(t, persisted.ContactEmail)
}

// A project profile edit has the same zero-value trap: the project form carries
// name, budget, allow-lists and status but no limit editor, so the rate limits
// must survive a routine budget change.
func TestUpdateProjectKeepsRateLimitsWhenFormOmitsThem(t *testing.T) {
	db := setupCompanyUpdateTest(t)
	company := &model.Company{Name: "Project Controls Co", OwnerUserId: 60}
	require.NoError(t, db.Create(company).Error)
	project := &model.BusinessProject{
		CompanyId: company.Id, Name: "Guarded Project", OwnerUserId: 60,
		BudgetQuota: 1000, Status: model.BusinessProjectStatusEnabled,
		RateLimitRPM: 40, RateLimitTPM: 60000, MaxConcurrentRequests: 5,
	}
	require.NoError(t, db.Create(project).Error)

	rec := callUpdateProject(t, project.Id,
		`{"name":"Guarded Project","budget_quota":2000,"status":1,"reason":"raise the budget"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"success":true`)

	var persisted model.BusinessProject
	require.NoError(t, db.First(&persisted, project.Id).Error)
	assert.Equal(t, 2000, persisted.BudgetQuota)
	assert.Equal(t, 40, persisted.RateLimitRPM)
	assert.EqualValues(t, 60000, persisted.RateLimitTPM)
	assert.Equal(t, 5, persisted.MaxConcurrentRequests)
}
