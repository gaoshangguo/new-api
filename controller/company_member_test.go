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

func setupCompanyMemberHandlerTest(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB := model.DB
	previousLogDB := model.LOG_DB
	previousRedis := common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.Company{},
		&model.CompanyMember{},
		&model.CustomerAssignment{},
		&model.BusinessAuditEvent{},
		&model.BalanceLedger{},
		&model.CasbinRule{},
	))
	model.DB = db
	model.LOG_DB = db
	common.RedisEnabled = false

	require.NoError(t, db.Create(&model.User{Id: 1, Username: "manager", Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "aff-manager"}).Error)
	require.NoError(t, db.Create(&model.User{Id: 2, Username: "customer-owner", Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "aff-owner"}).Error)
	require.NoError(t, db.Create(&model.User{Id: 3, Username: "team-member", Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "aff-member"}).Error)
	require.NoError(t, db.Create(&model.User{Id: 4, Username: "other-owner", Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "aff-other"}).Error)

	t.Cleanup(func() {
		model.DB = previousDB
		model.LOG_DB = previousLogDB
		common.RedisEnabled = previousRedis
	})
	return db
}

func callCreateCompany(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/business/companies", strings.NewReader(body))
	ctx.Set("id", 1)
	ctx.Set("username", "manager")
	ctx.Set("role", common.RoleRootUser)
	CreateCompany(ctx)
	return rec
}

// 代建客户时勾选的所有者与初始成员必须一并落库，前端才能在创建后立即看到成员。
func TestCreateCompanyWithInitialMembers(t *testing.T) {
	db := setupCompanyMemberHandlerTest(t)

	rec := callCreateCompany(t, `{"name":"Platform Built Enterprise","owner_user_id":2,"member_user_ids":[3]}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"success":true`)

	var company model.Company
	require.NoError(t, db.Where("name = ?", "Platform Built Enterprise").First(&company).Error)
	assert.Equal(t, 2, company.OwnerUserId)

	members, err := model.ListCompanyMembers(company.Id)
	require.NoError(t, err)
	require.Len(t, members, 2)
	assert.True(t, members[0].IsOwner)
	assert.Equal(t, 3, members[1].UserId)
}

// 勾选一个已属于其他企业的账号时整单失败，企业不会落库。
func TestCreateCompanyRejectsOccupiedMember(t *testing.T) {
	db := setupCompanyMemberHandlerTest(t)
	require.NoError(t, db.Create(&model.Company{Name: "Occupied Enterprise", OwnerUserId: 4}).Error)

	rec := callCreateCompany(t, `{"name":"Rejected Enterprise","owner_user_id":2,"member_user_ids":[4]}`)
	assert.Contains(t, rec.Body.String(), `"success":false`)

	var count int64
	require.NoError(t, db.Model(&model.Company{}).Where("name = ?", "Rejected Enterprise").Count(&count).Error)
	assert.Zero(t, count)
}

// 成员替换接口必须要求变更原因，并返回替换后的成员名单。
func TestUpdateCompanyMembersReplacesRoster(t *testing.T) {
	db := setupCompanyMemberHandlerTest(t)
	rec := callCreateCompany(t, `{"name":"Roster Enterprise","owner_user_id":2,"member_user_ids":[3]}`)
	require.Contains(t, rec.Body.String(), `"success":true`)
	var company model.Company
	require.NoError(t, db.Where("name = ?", "Roster Enterprise").First(&company).Error)

	update := func(body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Params = []gin.Param{{Key: "id", Value: strconv.Itoa(company.Id)}}
		ctx.Request = httptest.NewRequest(http.MethodPut, "/api/business/companies/"+strconv.Itoa(company.Id)+"/members", strings.NewReader(body))
		ctx.Set("id", 1)
		ctx.Set("username", "manager")
		ctx.Set("role", common.RoleRootUser)
		UpdateCompanyMembers(ctx)
		return recorder
	}

	missingReason := update(`{"user_ids":[]}`)
	assert.Contains(t, missingReason.Body.String(), "reason is required")

	cleared := update(`{"user_ids":[],"reason":"team offboarded"}`)
	require.Contains(t, cleared.Body.String(), `"success":true`)
	members, err := model.ListCompanyMembers(company.Id)
	require.NoError(t, err)
	require.Len(t, members, 1)
	assert.True(t, members[0].IsOwner)
}
