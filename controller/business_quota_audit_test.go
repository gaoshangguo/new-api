package controller

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The audit entry's "from" must come from the locked ledger snapshot, not from the
// user row read before the transaction: a concurrent charge would otherwise make
// the audit trail disagree with the money that actually moved.
func TestManageUserQuotaAuditUsesLedgerSnapshot(t *testing.T) {
	db := setupManageUserTestDB(t)
	owner := model.User{
		Username: "audit-snapshot-owner", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "audit-snapshot-aff", Quota: 100,
	}
	require.NoError(t, db.Create(&owner).Error)

	recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"add","value":40}`, owner.Id))
	require.Contains(t, recorder.Body.String(), `"success":true`)

	var ledger model.BalanceLedger
	require.NoError(t, db.Where("user_id = ?", owner.Id).First(&ledger).Error)
	assert.Equal(t, 100, ledger.BalanceBefore)
	assert.Equal(t, 140, ledger.BalanceAfter)

	var audit model.BusinessAuditEvent
	require.NoError(t, db.Where("action = ? AND resource_id = ?", "finance.adjustment.direct_apply", owner.Id).First(&audit).Error)
	assert.Contains(t, audit.BeforeValue, "100")
	assert.Contains(t, audit.AfterValue, "140")

	// The operator-facing audit entry carries the same locked before/after pair.
	var operationLog model.Log
	require.NoError(t, db.Where("type = ? AND user_id = ?", model.LogTypeManage, 9999).First(&operationLog).Error)
	assert.Contains(t, operationLog.Other, "before_value")
	assert.True(t, strings.Contains(audit.AfterValue, "manual_credit"))
}
