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

// setupSalesMemberTestDB prepares a database whose casbin tables the enforcer can
// load, so the sales scope decision uses the real policy path.
func setupSalesMemberTestDB(t *testing.T) *gorm.DB {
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
		&model.CompanyMember{},
		&model.CustomerAssignment{},
		&model.CasbinRule{},
		&model.AuthzRole{},
		&model.BusinessAuditEvent{},
		&model.Log{},
		&model.BusinessProject{},
		&model.BalanceLedger{},
		&model.BusinessConsumption{},
		&model.BillingStatement{},
		&model.VoucherGrant{},
		&model.UserVoucher{},
		&model.VoucherRedemption{},
		&model.ManualCreditRequest{},
		&model.BusinessFollowUp{},
		&model.BusinessProjectReminder{},
		&model.BusinessProjectBudgetReservation{},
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

func createSalesMemberTestUser(t *testing.T, db *gorm.DB, id int, username, roleKey string) *model.User {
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

func callSalesMembers(t *testing.T, method string, callerID, companyID int, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(method, "/api/business/sales/customers/1/members", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(companyID)}}
	ctx.Set("id", callerID)
	ctx.Set("username", "caller")
	ctx.Set("role", common.RoleCommonUser)
	if method == http.MethodPut {
		UpdateSalesCustomerMembers(ctx)
	} else {
		GetSalesCustomerMembers(ctx)
	}
	return rec
}

// The assigned sales user staffs their own customer: adding a member works, the
// roster comes back scoped to that customer, and an unassigned customer is out
// of reach for both reading and writing.
func TestSalesCustomerMembersAreScopedToTheAssignedCustomer(t *testing.T) {
	db := setupSalesMemberTestDB(t)

	sales := createSalesMemberTestUser(t, db, 20, "member-sales", authz.BusinessRoleSalesSupervisor)
	customerOwner := createSalesMemberTestUser(t, db, 40, "member-customer", "")
	memberUser := createSalesMemberTestUser(t, db, 41, "member-joined", "")
	otherOwner := createSalesMemberTestUser(t, db, 42, "other-member-customer", "")

	company := &model.Company{Name: "Member Scope Co", OwnerUserId: customerOwner.Id}
	require.NoError(t, db.Create(company).Error)
	otherCompany := &model.Company{Name: "Other Member Co", OwnerUserId: otherOwner.Id}
	require.NoError(t, db.Create(otherCompany).Error)
	_, err := model.AssignCustomer(company.Id, sales.Id, "handoff", model.BusinessActor{
		UserId: 1, Username: "root", RoleSnapshot: "system:100", IP: "127.0.0.1",
	})
	require.NoError(t, err)

	rec := callSalesMembers(t, http.MethodPut, sales.Id, company.Id,
		fmt.Sprintf(`{"user_ids":[%d],"reason":"add project manager"}`, memberUser.Id))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"success":true`)

	var rosterCount int64
	require.NoError(t, db.Model(&model.CompanyMember{}).
		Where("company_id = ? AND user_id = ?", company.Id, memberUser.Id).Count(&rosterCount).Error)
	assert.EqualValues(t, 1, rosterCount)
	// The sales projection must not leak member contact details on the write
	// response either.
	assert.NotContains(t, rec.Body.String(), "email")

	rec = callSalesMembers(t, http.MethodGet, sales.Id, company.Id, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "member-joined")
	assert.Contains(t, rec.Body.String(), `"is_owner":true`)

	// A customer assigned to someone else is out of scope for both routes.
	rec = callSalesMembers(t, http.MethodGet, sales.Id, otherCompany.Id, "")
	assert.Contains(t, rec.Body.String(), "outside your assigned scope")
	rec = callSalesMembers(t, http.MethodPut, sales.Id, otherCompany.Id,
		fmt.Sprintf(`{"user_ids":[%d],"reason":"hijack"}`, memberUser.Id))
	assert.Contains(t, rec.Body.String(), "outside your assigned scope")
	var untouched int64
	require.NoError(t, db.Model(&model.CompanyMember{}).
		Where("company_id = ?", otherCompany.Id).Count(&untouched).Error)
	assert.Zero(t, untouched)

	// Removing the member again leaves only the owner.
	rec = callSalesMembers(t, http.MethodPut, sales.Id, company.Id, `{"user_ids":[],"reason":"offboarded"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, db.Model(&model.CompanyMember{}).
		Where("company_id = ?", company.Id).Count(&rosterCount).Error)
	assert.Zero(t, rosterCount)
}

// A reason is mandatory: the roster change is written to the immutable audit log.
func TestSalesCustomerMembersRequiresReason(t *testing.T) {
	db := setupSalesMemberTestDB(t)
	sales := createSalesMemberTestUser(t, db, 21, "reason-sales", authz.BusinessRolePlatformManager)
	owner := createSalesMemberTestUser(t, db, 43, "reason-owner", "")
	memberUser := createSalesMemberTestUser(t, db, 44, "reason-joiner", "")
	company := &model.Company{Name: "Reason Co", OwnerUserId: owner.Id}
	require.NoError(t, db.Create(company).Error)

	rec := callSalesMembers(t, http.MethodPut, sales.Id, company.Id,
		fmt.Sprintf(`{"user_ids":[%d],"reason":"  "}`, memberUser.Id))
	assert.Contains(t, rec.Body.String(), "reason is required")
}
