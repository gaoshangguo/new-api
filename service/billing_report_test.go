package service

import (
	"bytes"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

func setupBillingReportExcelDisplay(t *testing.T) {
	t.Helper()
	previous := *operation_setting.GetGeneralSetting()
	previousQuota, previousRate := common.QuotaPerUnit, operation_setting.USDExchangeRate
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	common.QuotaPerUnit, operation_setting.USDExchangeRate = 1, 1
	t.Cleanup(func() {
		*operation_setting.GetGeneralSetting() = previous
		common.QuotaPerUnit, operation_setting.USDExchangeRate = previousQuota, previousRate
	})
}

func sampleBillingReport() *model.BillingReport {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local).Unix()
	end := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local).Unix()
	return &model.BillingReport{
		PeriodStart: start,
		PeriodEnd:   end,
		Users: []*model.BillingReportUserBill{
			{
				UserId:           111,
				Username:         "zhangsan",
				DisplayName:      "张三",
				TotalConsumption: 20,
				ClosingBalance:   80,
				Events: []model.BillingReportEvent{
					{At: start + 10, Type: "现金充值", Amount: 100, BalanceAfter: 100},
					{At: start + 20, Type: "现金消费", ModelName: "gpt-6.1-sol", Amount: -20, BalanceAfter: 80},
				},
			},
		},
		Companies: []*model.BillingReportCompanyBill{
			{
				CompanyId:          1,
				CompanyName:        "企业客户1",
				OwnerUserId:        186,
				OwnerUsername:      "testuser_deng2",
				TotalConsumption:   20,
				ClosingBalance:     80,
				VoucherConsumption: 15,
				VoucherBalance:     85,
				Events: []model.BillingReportEvent{
					{At: start + 10, Type: "现金充值", Amount: 100, BalanceAfter: 100},
					{At: start + 20, Type: "代金券充值", VoucherAmount: 100, BalanceAfter: 100, VoucherBalanceAfter: 100},
					{At: start + 30, Type: "现金消费", ModelName: "gpt-6.1-sol", ProjectName: "Production", TokenNames: "key-a;key-b", Amount: -20, BalanceAfter: 80, VoucherBalanceAfter: 100},
					{At: start + 40, Type: "代金券消费", ModelName: "seedance2.5", ProjectName: "Production", TokenNames: "key-a;key-b", VoucherAmount: -15, BalanceAfter: 80, VoucherBalanceAfter: 85},
				},
			},
		},
		Channels: []*model.BillingReportChannelBill{
			{
				ChannelId:        1,
				ChannelName:      "渠道1",
				TotalConsumption: 40,
				Events: []model.BillingReportEvent{
					{At: start + 10, Type: "渠道消费", ModelName: "gpt-6.1-sol", Amount: 20},
					{At: start + 20, Type: "渠道消费", ModelName: "gpt-image-2", Amount: 20},
				},
			},
		},
	}
}

func TestBuildBillingReportExcelMatchesTemplateWorkbook(t *testing.T) {
	setupBillingReportExcelDisplay(t)
	data, err := BuildBillingReportExcel(sampleBillingReport(), nil)
	require.NoError(t, err)
	f, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, f.Close()) })

	assert.Equal(t, []string{
		"用户账单汇总表",
		"用户账单明细表",
		"企业客户账单汇总表",
		"企业客户账单明细表",
		"上游渠道账单汇总表",
		"上游渠道账单明细表",
	}, f.GetSheetList())

	userSummary, err := f.GetRows("用户账单汇总表")
	require.NoError(t, err)
	require.Len(t, userSummary, 4)
	assert.Equal(t, "FoxMaas用户账单汇总表", userSummary[0][0])
	assert.Equal(t, []string{"序号", "用户ID", "用户名称", "账单起止日期", "账户实际消费金额", "账户余额", "明细"}, userSummary[1])
	assert.Equal(t, []string{"1", "111", "张三", "20261201-20261204", "20.00", "80.00", "查看明细"}, userSummary[2])
	assert.Equal(t, "合                          计", userSummary[3][0])
	formula, err := f.GetCellFormula("用户账单汇总表", "E4")
	require.NoError(t, err)
	assert.Equal(t, "SUM(E3:E3)", formula)
	merged, err := f.GetMergeCells("用户账单汇总表")
	require.NoError(t, err)
	assert.NotEmpty(t, merged)

	userDetail, err := f.GetRows("用户账单明细表")
	require.NoError(t, err)
	assert.Equal(t, "FoxMaas用户账单明细表", userDetail[0][0])
	assert.Equal(t, "用户ID", userDetail[1][0])
	assert.Equal(t, "111", userDetail[1][2])
	assert.Equal(t, "张三", userDetail[1][4])
	assert.Equal(t, "账单起止日期", userDetail[1][5])
	assert.Equal(t, "20261201-20261204", userDetail[1][6])
	assert.Equal(t, "序号", userDetail[2][0])
	assert.Equal(t, "现金充值", userDetail[5][2])
	assert.Equal(t, "100.00", userDetail[5][4])
	assert.Equal(t, "100.00", userDetail[5][5])
	assert.Equal(t, "20261201", userDetail[5][1])
	assert.Equal(t, "现金消费", userDetail[6][2])
	assert.Equal(t, "gpt-6.1-sol", userDetail[6][3])
	assert.Equal(t, "-20.00", userDetail[6][4])
	formula, err = f.GetCellFormula("用户账单明细表", "F7")
	require.NoError(t, err)
	assert.Equal(t, "F6+E7", formula)

	companySummary, err := f.GetRows("企业客户账单汇总表")
	require.NoError(t, err)
	assert.Equal(t, "FoxMaas企业客户账单汇总表", companySummary[0][0])
	assert.Equal(t, "186/testuser_deng2", companySummary[2][3])
	assert.Equal(t, "20.00", companySummary[2][5])
	assert.Equal(t, "80.00", companySummary[2][6])
	assert.Equal(t, "15.00", companySummary[2][7])
	assert.Equal(t, "85.00", companySummary[2][8])
	formula, err = f.GetCellFormula("企业客户账单汇总表", "F4")
	require.NoError(t, err)
	assert.Equal(t, "SUM(F3:F3)", formula)

	companyDetail, err := f.GetRows("企业客户账单明细表")
	require.NoError(t, err)
	assert.Equal(t, "FoxMaas企业客户账单明细表", companyDetail[0][0])
	assert.Equal(t, "1", companyDetail[1][1])
	assert.Equal(t, "企业客户1", companyDetail[1][6])
	assert.Equal(t, "20261201-20261204", companyDetail[1][10])
	assert.Equal(t, "Production", companyDetail[7][2])
	assert.Equal(t, "key-a;key-b", companyDetail[7][3])
	assert.Equal(t, "代金券充值", companyDetail[6][4])
	assert.Equal(t, "100.00", companyDetail[6][8])
	formula, err = f.GetCellFormula("企业客户账单明细表", "H8")
	require.NoError(t, err)
	assert.Equal(t, "H7+G8", formula)
	formula, err = f.GetCellFormula("企业客户账单明细表", "J9")
	require.NoError(t, err)
	assert.Equal(t, "J8+I9", formula)

	channelSummary, err := f.GetRows("上游渠道账单汇总表")
	require.NoError(t, err)
	assert.Equal(t, "FoxMaas上游渠道账单汇总表", channelSummary[0][0])
	assert.Equal(t, "1", channelSummary[2][0])
	assert.Equal(t, "1", channelSummary[2][1])
	assert.Equal(t, "渠道1", channelSummary[2][2])
	assert.Equal(t, "20261201-20261204", channelSummary[2][3])
	assert.Equal(t, "40.00", channelSummary[2][4])
	assert.Equal(t, "查看明细", channelSummary[2][5])
	formula, err = f.GetCellFormula("上游渠道账单汇总表", "E4")
	require.NoError(t, err)
	assert.Equal(t, "SUM(E3:E3)", formula)

	channelDetail, err := f.GetRows("上游渠道账单明细表")
	require.NoError(t, err)
	assert.Equal(t, "FoxMaas上游渠道账单明细表", channelDetail[0][0])
	assert.Equal(t, "渠道ID", channelDetail[1][0])
	assert.Equal(t, "1", channelDetail[1][1])
	assert.Equal(t, "渠道1", channelDetail[1][2])
	assert.Equal(t, "20261201-20261204", channelDetail[1][4])
	assert.Equal(t, "gpt-6.1-sol", channelDetail[3][2])
	assert.Equal(t, "20.00", channelDetail[3][3])
}

func TestBuildBillingReportExcelHonorsSelectedReports(t *testing.T) {
	setupBillingReportExcelDisplay(t)
	data, err := BuildBillingReportExcel(sampleBillingReport(), []string{model.BillingReportTypeCompany})
	require.NoError(t, err)
	f, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer f.Close()
	assert.Equal(t, []string{"企业客户账单汇总表", "企业客户账单明细表"}, f.GetSheetList())

	_, err = BuildBillingReportExcel(sampleBillingReport(), []string{"unknown"})
	require.Error(t, err)
}

func TestBuildBillingReportExcelEmptyReportStillHasHeaders(t *testing.T) {
	setupBillingReportExcelDisplay(t)
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local).Unix()
	end := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local).Unix()
	data, err := BuildBillingReportExcel(&model.BillingReport{PeriodStart: start, PeriodEnd: end}, nil)
	require.NoError(t, err)
	f, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer f.Close()
	for sheet, expected := range map[string]string{
		"用户账单明细表":   "序号",
		"企业客户账单明细表": "序号",
		"上游渠道账单明细表": "序号",
	} {
		rows, err := f.GetRows(sheet)
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(rows), 3, sheet)
		assert.Equal(t, expected, rows[2][0], sheet)
	}
}

func TestBuildBillingReportExcelTreatsUntrustedTextAsLiteral(t *testing.T) {
	setupBillingReportExcelDisplay(t)
	report := sampleBillingReport()
	report.Users[0].Events[1].ModelName = `=HYPERLINK("https://example.invalid")`
	report.Users[0].Events[1].Remark = `+SUM(1,2)`
	data, err := BuildBillingReportExcel(report, []string{model.BillingReportTypeUser})
	require.NoError(t, err)
	f, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer f.Close()
	formula, err := f.GetCellFormula("用户账单明细表", "D7")
	require.NoError(t, err)
	assert.Empty(t, formula)
	value, err := f.GetCellValue("用户账单明细表", "D7")
	require.NoError(t, err)
	assert.Equal(t, `=HYPERLINK("https://example.invalid")`, value)
	formula, err = f.GetCellFormula("用户账单明细表", "G7")
	require.NoError(t, err)
	assert.Empty(t, formula)
}
