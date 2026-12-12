package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupPaidQuotaMigrationFixture(t *testing.T) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(
		&Company{},
		&CompanyMember{},
		&BusinessProject{},
		&BusinessProjectBudgetReservation{},
		&BusinessProjectReminder{},
		&BusinessConsumption{},
		&BalanceLedger{},
		&BusinessAuditEvent{},
		&VoucherGrant{},
		&UserVoucher{},
		&VoucherRedemption{},
		&BillingStatement{},
	))
	for _, table := range []interface{}{
		&BillingStatement{},
		&VoucherRedemption{},
		&UserVoucher{},
		&VoucherGrant{},
		&BusinessConsumption{},
		&BalanceLedger{},
		&BusinessAuditEvent{},
		&BusinessProjectBudgetReservation{},
		&BusinessProjectReminder{},
		&BusinessProject{},
		&Company{},
		&CompanyMember{},
		&User{},
	} {
		require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true, SkipHooks: true}).Unscoped().Delete(table).Error)
	}
}

// 迁移回填后，每一笔历史消费都必须满足 paid + voucher == quota，否则按现金口径
// 统计的预算与营收会凭空缩水。
func TestBackfillBusinessConsumptionPaidQuotaKeepsCashTotal(t *testing.T) {
	setupPaidQuotaMigrationFixture(t)

	// 直接插入“回填前”的行：paid/voucher 都是零值。
	rows := []BusinessConsumption{
		{CompanyId: 1, ProjectId: 1, UserId: 1, TokenId: 1, RequestId: "legacy-1", Quota: 500},
		{CompanyId: 1, ProjectId: 1, UserId: 1, TokenId: 1, RequestId: "legacy-2", Quota: 250},
	}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(&rows).Error)

	require.NoError(t, backfillBusinessConsumptionPaidQuota())

	var stored []BusinessConsumption
	require.NoError(t, DB.Order("id asc").Find(&stored).Error)
	require.Len(t, stored, 2)
	for _, row := range stored {
		assert.Equal(t, row.Quota, row.PaidQuota)
		assert.Zero(t, row.VoucherQuota)
		assert.Equal(t, row.Quota, row.PaidQuota+row.VoucherQuota)
	}

	// 再次执行必须幂等：全额券支付的行（paid=0、voucher>0）不能被改回现金。
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(&BusinessConsumption{
		CompanyId: 1, ProjectId: 1, UserId: 1, TokenId: 1,
		RequestId: "voucher-only", Quota: 300, VoucherQuota: 300, PaidQuota: 0,
	}).Error)
	require.NoError(t, backfillBusinessConsumptionPaidQuota())

	var voucherOnly BusinessConsumption
	require.NoError(t, DB.Where("request_id = ?", "voucher-only").First(&voucherOnly).Error)
	assert.Zero(t, voucherOnly.PaidQuota, "全额券抵扣的行不能被回填成现金")
	assert.Equal(t, 300, voucherOnly.VoucherQuota)
}

// 消费投影必须拒绝 voucher + paid 与 quota 不一致的写入，这条恒等式是结账与
// 返点基数的唯一保证。
func TestRecordBusinessConsumptionRejectsInconsistentVoucherSplit(t *testing.T) {
	setupPaidQuotaMigrationFixture(t)
	company := &Company{Name: "Split Enterprise", OwnerUserId: 1}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(company).Error)
	project := &BusinessProject{CompanyId: company.Id, Name: "Split Project", OwnerUserId: 1, Status: BusinessProjectStatusEnabled}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(project).Error)
	token := &Token{UserId: 1, ProjectId: project.Id, Name: "split-token", Key: "split-key"}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(token).Error)

	err := RecordBusinessConsumption(RecordBusinessConsumptionParams{
		RequestId:    "split-bad",
		UserId:       1,
		TokenId:      token.Id,
		Quota:        100,
		VoucherQuota: 200,
	})
	require.Error(t, err)

	require.NoError(t, RecordBusinessConsumption(RecordBusinessConsumptionParams{
		RequestId:    "split-good",
		UserId:       1,
		TokenId:      token.Id,
		Quota:        100,
		VoucherQuota: 40,
	}))
	var stored BusinessConsumption
	require.NoError(t, DB.Where("request_id = ?", "split-good").First(&stored).Error)
	assert.Equal(t, 40, stored.VoucherQuota)
	assert.Equal(t, 60, stored.PaidQuota)
}

// 项目预算只按现金扣减：券消费不应占用预算。
func TestBusinessProjectBudgetIgnoresVoucherQuota(t *testing.T) {
	setupPaidQuotaMigrationFixture(t)
	company := &Company{Name: "Budget Enterprise", OwnerUserId: 1}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(company).Error)
	project := &BusinessProject{CompanyId: company.Id, Name: "Budget Project", OwnerUserId: 1, Status: BusinessProjectStatusEnabled, BudgetQuota: 1000}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(project).Error)
	token := &Token{UserId: 1, ProjectId: project.Id, Name: "budget-token", Key: "budget-key"}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(token).Error)

	// 全额券消费：现金为 0，不建立现金预算预扣；项目预算只按现金统计。
	require.NoError(t, RecordBusinessConsumption(RecordBusinessConsumptionParams{
		RequestId: "budget-voucher", UserId: 1, TokenId: token.Id,
		Quota: 800, VoucherQuota: 800,
	}))
	used, reserved, pending, err := businessProjectBudgetUsage(DB, project.Id)
	require.NoError(t, err)
	assert.Zero(t, used, "全额券消费不消耗项目预算")
	assert.Zero(t, reserved)
	assert.False(t, pending)

	// 部分券消费：只为现金部分建立预算预扣。
	require.NoError(t, ReserveBusinessProjectBudget(token.Id, 1, "budget-cash", 200))
	require.NoError(t, RecordBusinessConsumption(RecordBusinessConsumptionParams{
		RequestId: "budget-cash", UserId: 1, TokenId: token.Id,
		Quota: 300, VoucherQuota: 100,
	}))
	used, _, _, err = businessProjectBudgetUsage(DB, project.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(200), used, "只有现金部分计入预算")
}

// 月度对账单：结账金额必须是现金部分，券与过期券单列，且重复生成幂等。
func TestGenerateBillingStatementSplitsCashAndVoucher(t *testing.T) {
	setupPaidQuotaMigrationFixture(t)
	company := &Company{Name: "Statement Enterprise", OwnerUserId: 1}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(company).Error)
	project := &BusinessProject{CompanyId: company.Id, Name: "Statement Project", OwnerUserId: 1, Status: BusinessProjectStatusEnabled}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(project).Error)
	token := &Token{UserId: 1, ProjectId: project.Id, Name: "statement-token", Key: "statement-key"}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(token).Error)

	period := "2026-11"
	start, _, err := BillingStatementPeriodRange(period)
	require.NoError(t, err)
	// 期间内：一笔全额券、一笔部分券。
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(&BusinessConsumption{
		CompanyId: company.Id, ProjectId: project.Id, UserId: 1, TokenId: token.Id,
		RequestId: "stmt-1", Quota: 500, VoucherQuota: 500, PaidQuota: 0, CreatedAt: start + 60,
	}).Error)
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(&BusinessConsumption{
		CompanyId: company.Id, ProjectId: project.Id, UserId: 1, TokenId: token.Id,
		RequestId: "stmt-2", Quota: 400, VoucherQuota: 100, PaidQuota: 300, CreatedAt: start + 120,
	}).Error)
	// 期间外：不应计入。
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(&BusinessConsumption{
		CompanyId: company.Id, ProjectId: project.Id, UserId: 1, TokenId: token.Id,
		RequestId: "stmt-out", Quota: 999, VoucherQuota: 0, PaidQuota: 999, CreatedAt: start - 60,
	}).Error)

	statement, err := GenerateBillingStatement(company.Id, period)
	require.NoError(t, err)
	assert.Equal(t, int64(900), statement.TotalUsageQuota)
	assert.Equal(t, int64(600), statement.VoucherQuota)
	assert.Equal(t, int64(300), statement.PaidQuota, "结账金额只含现金部分")

	// 重复生成覆盖同一行，不产生第二条记录。
	again, err := GenerateBillingStatement(company.Id, period)
	require.NoError(t, err)
	assert.Equal(t, statement.Id, again.Id)
	var count int64
	require.NoError(t, DB.Model(&BillingStatement{}).Where("company_id = ? AND period = ?", company.Id, period).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// 确认后期间冻结，重新生成不得改变金额。
	confirmed, err := ConfirmBillingStatement(statement.Id, BusinessActor{UserId: 1, Username: "finance-approver"})
	require.NoError(t, err)
	assert.Equal(t, BillingStatementStatusConfirmed, confirmed.Status)

	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(&BusinessConsumption{
		CompanyId: company.Id, ProjectId: project.Id, UserId: 1, TokenId: token.Id,
		RequestId: "stmt-late", Quota: 100, VoucherQuota: 0, PaidQuota: 100, CreatedAt: start + 600,
	}).Error)
	frozen, err := GenerateBillingStatement(company.Id, period)
	require.NoError(t, err)
	assert.Equal(t, int64(300), frozen.PaidQuota, "已确认的对账单不能再被重算")
}

// 券核销流水与消费投影的差额必须显式暴露，不能被悄悄吸收。
func TestBillingStatementReportsVoucherDiscrepancy(t *testing.T) {
	setupPaidQuotaMigrationFixture(t)
	company := &Company{Name: "Discrepancy Enterprise", OwnerUserId: 1}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(company).Error)
	project := &BusinessProject{CompanyId: company.Id, Name: "Discrepancy Project", OwnerUserId: 1, Status: BusinessProjectStatusEnabled}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(project).Error)
	token := &Token{UserId: 1, ProjectId: project.Id, Name: "discrepancy-token", Key: "discrepancy-key"}
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(token).Error)

	period := "2026-10"
	start, _, err := BillingStatementPeriodRange(period)
	require.NoError(t, err)
	// 券池花掉 200，但消费投影只记录了 100（模拟 best-effort 写入失败）。
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(&BusinessConsumption{
		CompanyId: company.Id, ProjectId: project.Id, UserId: 1, TokenId: token.Id,
		RequestId: "disc-1", Quota: 250, VoucherQuota: 100, PaidQuota: 150, CreatedAt: start + 60,
	}).Error)
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).Create(&VoucherRedemption{
		RequestId: "disc-1", UserVoucherId: 99, UserId: 1, CompanyId: company.Id,
		Quota: 200, EntryType: VoucherRedemptionReserve, CreatedAt: start + 60,
	}).Error)

	statement, err := GenerateBillingStatement(company.Id, period)
	require.NoError(t, err)
	assert.Equal(t, int64(100), statement.DiscrepancyQuota, "券流水与投影的差额必须显式暴露")
	assert.Equal(t, int64(150), statement.PaidQuota)
}

// 期间解析必须使用本地月界，且拒绝非法格式。
func TestBillingStatementPeriodRange(t *testing.T) {
	start, end, err := BillingStatementPeriodRange("2026-11")
	require.NoError(t, err)
	assert.Equal(t, common.GetTimestamp()-(common.GetTimestamp()%86400)-start >= 0, true)
	assert.Greater(t, end, start)

	_, _, err = BillingStatementPeriodRange("2026-13")
	require.Error(t, err)
	_, _, err = BillingStatementPeriodRange("not-a-period")
	require.Error(t, err)
}
