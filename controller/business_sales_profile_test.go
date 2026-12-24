package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// callSalesProfileUpdate drives the sales profile endpoint as the given caller.
func callSalesProfileUpdate(t *testing.T, callerID, callerRole, companyID int, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPut, "/api/business/sales/customers/1/profile", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(companyID)}}
	ctx.Set("id", callerID)
	ctx.Set("username", "caller")
	ctx.Set("role", callerRole)
	UpdateSalesCustomerProfile(ctx)
	return rec
}

// setupSalesProfileTestDB prepares a database whose casbin tables the
// authorization enforcer can load, so scope decisions use the real policy path
// instead of a hand-rolled role check.
func setupSalesProfileTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousRedisEnabled := common.RedisEnabled
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	common.RedisEnabled = false
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	model.DB, model.LOG_DB = db, db
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.Company{},
		&model.CustomerAssignment{},
		&model.CasbinRule{},
		&model.AuthzRole{},
		&model.BusinessAuditEvent{},
		&model.Log{},
	))
	require.NoError(t, authz.Init(db))
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.RedisEnabled = previousRedisEnabled
		common.SetDatabaseTypes(previousMainType, previousLogType)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func createSalesProfileTestUser(t *testing.T, db *gorm.DB, id int, username, roleKey string) *model.User {
	t.Helper()
	user := &model.User{
		Id:       id,
		Username: username,
		Password: "password",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		AffCode:  username + "-aff",
	}
	require.NoError(t, db.Create(user).Error)
	if roleKey != "" {
		require.NoError(t, db.Create(&model.CasbinRule{
			Ptype: "g",
			V0:    authz.UserSubject(id),
			V1:    authz.RoleSubject(roleKey),
		}).Error)
		require.NoError(t, authz.ReloadPolicy())
	}
	return user
}

func assignSalesProfileCustomer(t *testing.T, companyID, salesUserID int) {
	t.Helper()
	_, err := model.AssignCustomer(companyID, salesUserID, "handoff", model.BusinessActor{
		UserId: 1, Username: "root", RoleSnapshot: "system:100", IP: "127.0.0.1",
	})
	require.NoError(t, err)
}

// The sales workspace may only reach customers actively assigned to the caller.
// A profile edit must not become a way to rename another company or to edit a
// customer after an assignment was revoked.
func TestSalesProfileUpdateIsScopedToAssignedCustomer(t *testing.T) {
	db := setupSalesProfileTestDB(t)

	sales := createSalesProfileTestUser(t, db, 20, "assigned-sales", authz.BusinessRoleSalesSupervisor)
	otherSales := createSalesProfileTestUser(t, db, 30, "other-sales", authz.BusinessRoleSalesSupervisor)
	customer := createSalesProfileTestUser(t, db, 40, "assigned-customer", "")
	otherCustomer := createSalesProfileTestUser(t, db, 41, "other-customer", "")

	company := &model.Company{Name: "Assigned Enterprise", OwnerUserId: customer.Id}
	require.NoError(t, db.Create(company).Error)
	otherCompany := &model.Company{Name: "Other Enterprise", OwnerUserId: otherCustomer.Id}
	require.NoError(t, db.Create(otherCompany).Error)

	assignSalesProfileCustomer(t, company.Id, sales.Id)

	rec := callSalesProfileUpdate(t, sales.Id, common.RoleCommonUser, company.Id,
		`{"name":"Assigned Enterprise Renamed","contact_name":"Alice"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"success":true`)

	var reloaded model.Company
	require.NoError(t, db.First(&reloaded, company.Id).Error)
	assert.Equal(t, "Assigned Enterprise Renamed", reloaded.Name)
	assert.Equal(t, "Alice", reloaded.ContactName)

	// A customer assigned to someone else is outside this caller's scope.
	rec = callSalesProfileUpdate(t, sales.Id, common.RoleCommonUser, otherCompany.Id,
		`{"name":"Hijacked Name"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "outside your assigned scope")

	var untouched model.Company
	require.NoError(t, db.First(&untouched, otherCompany.Id).Error)
	assert.Equal(t, "Other Enterprise", untouched.Name)

	// A customer with no active assignment is also out of scope, even for a
	// caller who was previously assigned: revoking must be immediate.
	require.NoError(t, db.Model(&model.CustomerAssignment{}).
		Where("company_id = ? AND sales_user_id = ?", company.Id, sales.Id).
		Update("active", false).Error)
	rec = callSalesProfileUpdate(t, sales.Id, common.RoleCommonUser, company.Id,
		`{"name":"After Revocation"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "outside your assigned scope")
	require.NoError(t, db.First(&reloaded, company.Id).Error)
	assert.Equal(t, "Assigned Enterprise Renamed", reloaded.Name)

	// A different sales user never inherits the first one's assignment.
	rec = callSalesProfileUpdate(t, otherSales.Id, common.RoleCommonUser, company.Id,
		`{"name":"Hijacked By Another Sales"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "outside your assigned scope")
	require.NoError(t, db.First(&reloaded, company.Id).Error)
	assert.Equal(t, "Assigned Enterprise Renamed", reloaded.Name)

	// Their own customer stays editable, so the rejection above is scope rather
	// than a blanket denial.
	assignSalesProfileCustomer(t, otherCompany.Id, otherSales.Id)
	rec = callSalesProfileUpdate(t, otherSales.Id, common.RoleCommonUser, otherCompany.Id,
		`{"name":"Other Enterprise Renamed"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"success":true`)
	require.NoError(t, db.First(&untouched, otherCompany.Id).Error)
	assert.Equal(t, "Other Enterprise Renamed", untouched.Name)
}

// The platform manager keeps the existing scoped path: an assignment is not
// required because that role owns every customer.
func TestSalesProfileUpdateAllowsPlatformManager(t *testing.T) {
	db := setupSalesProfileTestDB(t)

	manager := createSalesProfileTestUser(t, db, 50, "platform-manager", authz.BusinessRolePlatformManager)
	customer := createSalesProfileTestUser(t, db, 51, "manager-customer", "")
	company := &model.Company{Name: "Manager Enterprise", OwnerUserId: customer.Id}
	require.NoError(t, db.Create(company).Error)

	rec := callSalesProfileUpdate(t, manager.Id, common.RoleCommonUser, company.Id,
		`{"name":"Manager Enterprise Updated"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"success":true`)

	var reloaded model.Company
	require.NoError(t, db.First(&reloaded, company.Id).Error)
	assert.Equal(t, "Manager Enterprise Updated", reloaded.Name)
}
