package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupManageUserTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousRedisEnabled := common.RedisEnabled
	previousMainDatabaseType, previousLogDatabaseType := common.MainDatabaseType(), common.LogDatabaseType()
	common.RedisEnabled = false
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	model.DB, model.LOG_DB = db, db
	require.NoError(t, db.AutoMigrate(
		&model.User{}, &model.UserSession{}, &model.Log{}, &model.CasbinRule{}, &model.AuthzRole{}, &model.Company{},
		&model.BalanceLedger{}, &model.ManualCreditRequest{}, &model.BusinessAuditEvent{},
		// A positive credit rearms the low-balance reminder, so its table must exist.
		&model.UserLowBalanceState{},
	))

	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.RedisEnabled = previousRedisEnabled
		common.SetDatabaseTypes(previousMainDatabaseType, previousLogDatabaseType)
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func performManageUserRequest(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/user/manage", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("id", 9999)
	c.Set("role", common.RoleRootUser)
	c.Set("username", "root-operator")
	ManageUser(c)
	return recorder
}

func TestManageUserDisableAdvancesAuthVersionOnceAndRevokesSession(t *testing.T) {
	db := setupManageUserTestDB(t)
	now := time.Now().Unix()
	user := model.User{
		Username: "managed-disable-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1,
	}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&model.UserSession{
		SID: "managed-disable-session", UserID: user.Id, Version: 1, UserAuthVersion: 1,
		Status: model.UserSessionStatusActive, RefreshHash: "refresh-hash", LoginMethod: "password",
		LastActiveAt: now, ExpiresAt: now + 3600,
	}).Error)

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"disable"}`, user.Id))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"success":true`)

	var updated model.User
	require.NoError(t, db.First(&updated, user.Id).Error)
	assert.Equal(t, common.UserStatusDisabled, updated.Status)
	assert.EqualValues(t, 2, updated.AuthVersion)
	var session model.UserSession
	require.NoError(t, db.First(&session, "sid = ?", "managed-disable-session").Error)
	assert.Equal(t, model.UserSessionStatusRevoked, session.Status)
}

func TestManageUserDemoteAdvancesAuthVersionAndRevokesSessionsOnce(t *testing.T) {
	db := setupManageUserTestDB(t)
	previousMaster := common.IsMasterNode
	common.IsMasterNode = false
	t.Cleanup(func() { common.IsMasterNode = previousMaster })
	require.NoError(t, authz.Init(db))

	now := time.Now().Unix()
	user := model.User{
		Username: "managed-demote-user", Password: "password", Role: common.RoleAdminUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1,
	}
	require.NoError(t, db.Create(&user).Error)
	for _, sid := range []string{"managed-demote-session-one", "managed-demote-session-two"} {
		require.NoError(t, db.Create(&model.UserSession{
			SID: sid, UserID: user.Id, Version: 1, UserAuthVersion: 1,
			Status: model.UserSessionStatusActive, RefreshHash: "refresh-" + sid, LoginMethod: "password",
			LastActiveAt: now, ExpiresAt: now + 3600,
		}).Error)
	}

	sessionUpdateCount := 0
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("test:count_demote_session_updates", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "user_sessions" {
			sessionUpdateCount++
		}
	}))

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"demote"}`, user.Id))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"success":true`)

	var updated model.User
	require.NoError(t, db.First(&updated, user.Id).Error)
	assert.Equal(t, common.RoleCommonUser, updated.Role)
	assert.EqualValues(t, 2, updated.AuthVersion)
	var sessions []model.UserSession
	require.NoError(t, db.Where("user_id = ?", user.Id).Order("sid asc").Find(&sessions).Error)
	require.Len(t, sessions, 2)
	for _, session := range sessions {
		assert.Equal(t, model.UserSessionStatusRevoked, session.Status)
		assert.Equal(t, "admin_demote", session.RevokedReason)
	}
	assert.Equal(t, 1, sessionUpdateCount)
}

func TestManageUserDeleteReturnsImmediatelyAndUnknownActionFails(t *testing.T) {
	db := setupManageUserTestDB(t)
	deleted := model.User{
		Username: "managed-delete-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "delete-aff",
	}
	require.NoError(t, db.Create(&deleted).Error)

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"delete"}`, deleted.Id))
	assert.Contains(t, recorder.Body.String(), `"success":true`)
	var deletedCount int64
	require.NoError(t, db.Unscoped().Model(&model.User{}).Where("id = ? AND deleted_at IS NOT NULL", deleted.Id).Count(&deletedCount).Error)
	assert.EqualValues(t, 1, deletedCount)

	unchanged := model.User{
		Username: "managed-unknown-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "unknown-aff",
	}
	require.NoError(t, db.Create(&unchanged).Error)
	recorder = performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"unknown"}`, unchanged.Id))
	assert.Contains(t, recorder.Body.String(), `"success":false`)
	require.NoError(t, db.First(&unchanged, unchanged.Id).Error)
	assert.EqualValues(t, 1, unchanged.AuthVersion)
	assert.Equal(t, common.UserStatusEnabled, unchanged.Status)
}

// 企业客户也允许后台直接调额度（防止财务流程强制拦截逻辑回归）。
func TestManageUserAdjustsQuotaForCompanyOwner(t *testing.T) {
	db := setupManageUserTestDB(t)
	owner := model.User{
		Username: "enterprise-owner", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "enterprise-owner-aff",
	}
	require.NoError(t, db.Create(&owner).Error)
	require.NoError(t, db.Create(&model.Company{Name: "Owner Enterprise", OwnerUserId: owner.Id}).Error)

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"add","value":250}`, owner.Id))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"success":true`)

	var updated model.User
	require.NoError(t, db.First(&updated, owner.Id).Error)
	assert.Equal(t, 250, updated.Quota)

	// The wallet moved, so the money must also exist in the append-only ledger:
	// otherwise the statement, the finance export and the assigned sales user's
	// "credits last 30 days" all miss a top-up the platform actually applied.
	var ledger model.BalanceLedger
	require.NoError(t, db.Where("user_id = ? AND entry_type = ?", owner.Id, model.LedgerEntryManualCredit).First(&ledger).Error)
	assert.Equal(t, 250, ledger.Amount)
	assert.Equal(t, 0, ledger.BalanceBefore)
	assert.Equal(t, 250, ledger.BalanceAfter)
	assert.Equal(t, ownerAffiliateCompanyID(t, db, owner.Id), ledger.CompanyId)
	assert.Equal(t, "admin_quota_adjustment", ledger.ReferenceType)

	// The change is not a reviewed adjustment, so it must not appear in the
	// maker-checker queue: an already-approved request there would sit next to
	// real reviewed ones and misrepresent how the money moved.
	var adjustments int64
	require.NoError(t, db.Model(&model.ManualCreditRequest{}).Count(&adjustments).Error)
	assert.Zero(t, adjustments)

	// The ledger points at the audit event that carries operator, reason and the
	// before/after balance, so the movement stays explainable.
	var event model.BusinessAuditEvent
	require.NoError(t, db.First(&event, ledger.ReferenceId).Error)
	assert.Equal(t, "finance.adjustment.direct_apply", event.Action)
	assert.Equal(t, owner.Id, event.ResourceId)
	assert.NotEmpty(t, event.BeforeValue)
	assert.NotEmpty(t, event.AfterValue)
}

// A direct adjustment is attributed to the wallet owner's enterprise, matching
// the paid-credit path, so the company ledger and the sales exports see it. A
// personal wallet without an enterprise keeps company_id = 0 and is adopted by
// CreateCompany later.
func TestManageUserQuotaSubtractAndOverrideRecordSignedLedgerRows(t *testing.T) {
	db := setupManageUserTestDB(t)
	owner := model.User{
		Username: "quota-ledger-owner", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "quota-ledger-aff", Quota: 500,
	}
	require.NoError(t, db.Create(&owner).Error)

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"subtract","value":200}`, owner.Id))
	require.Contains(t, recorder.Body.String(), `"success":true`)
	recorder = performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"override","value":100}`, owner.Id))
	require.Contains(t, recorder.Body.String(), `"success":true`)

	var ledgers []model.BalanceLedger
	require.NoError(t, db.Where("user_id = ? AND entry_type IN ?", owner.Id,
		[]string{model.LedgerEntryManualCredit, model.LedgerEntryManualDebit}).
		Order("id asc").Find(&ledgers).Error)
	require.Len(t, ledgers, 2)
	assert.Equal(t, -200, ledgers[0].Amount)
	assert.Equal(t, 300, ledgers[0].BalanceAfter)
	assert.Equal(t, -200, ledgers[1].Amount)
	assert.Equal(t, 100, ledgers[1].BalanceAfter)

	var updated model.User
	require.NoError(t, db.First(&updated, owner.Id).Error)
	assert.Equal(t, 100, updated.Quota)
}

// An override to the value already stored is not a financial event: it must not
// write a zero-amount ledger row that a finance reader would have to explain.
func TestManageUserQuotaOverrideToCurrentValueWritesNoLedger(t *testing.T) {
	db := setupManageUserTestDB(t)
	owner := model.User{
		Username: "quota-same-owner", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "quota-same-aff", Quota: 70,
	}
	require.NoError(t, db.Create(&owner).Error)

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"override","value":70}`, owner.Id))
	require.Contains(t, recorder.Body.String(), `"success":true`)

	var ledgerCount int64
	require.NoError(t, db.Model(&model.BalanceLedger{}).Count(&ledgerCount).Error)
	assert.Zero(t, ledgerCount)
	var adjustmentCount int64
	require.NoError(t, db.Model(&model.ManualCreditRequest{}).Count(&adjustmentCount).Error)
	assert.Zero(t, adjustmentCount)
}

// A decrease larger than the balance must fail closed: the wallet stays put and
// no ledger row claims a negative balance.
func TestManageUserQuotaDecreaseCannotMakeBalanceNegative(t *testing.T) {
	db := setupManageUserTestDB(t)
	owner := model.User{
		Username: "quota-negative-owner", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "quota-negative-aff", Quota: 30,
	}
	require.NoError(t, db.Create(&owner).Error)

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"subtract","value":31}`, owner.Id))
	assert.Contains(t, recorder.Body.String(), `"success":false`)

	var updated model.User
	require.NoError(t, db.First(&updated, owner.Id).Error)
	assert.Equal(t, 30, updated.Quota)
	var ledgerCount int64
	require.NoError(t, db.Model(&model.BalanceLedger{}).Count(&ledgerCount).Error)
	assert.Zero(t, ledgerCount)
}

func ownerAffiliateCompanyID(t *testing.T, db *gorm.DB, ownerUserId int) int {
	t.Helper()
	var company model.Company
	require.NoError(t, db.Where("owner_user_id = ?", ownerUserId).First(&company).Error)
	return company.Id
}
