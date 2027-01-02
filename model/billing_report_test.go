package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetBillingReportBuildsUserCompanyAndChannelBills(t *testing.T) {
	_, _, customer, company, project := setupBusinessFixture(t, 400)
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local).Unix()
	end := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local).Unix()

	token := &Token{
		UserId:      customer.Id,
		ProjectId:   project.Id,
		Key:         "billing-report-" + common.GetUUID(),
		Status:      common.TokenStatusEnabled,
		Name:        "proj-key",
		Group:       "default",
		ExpiredTime: -1,
	}
	require.NoError(t, DB.Create(token).Error)

	priorTopUp := &BalanceLedger{
		CompanyId:                company.Id,
		UserId:                   customer.Id,
		Amount:                   400,
		FundingSource:            WalletCreditSourcePayment,
		BalanceSnapshotAvailable: true,
		BalanceBefore:            0,
		BalanceAfter:             400,
		EntryType:                LedgerEntryTopUp,
		ReferenceType:            "topup",
		ReferenceId:              1,
		Reason:                   "prior topup",
		CreatedAt:                start - 3600,
	}
	require.NoError(t, DB.Create(priorTopUp).Error)
	inPeriodTopUp := &BalanceLedger{
		CompanyId:                company.Id,
		UserId:                   customer.Id,
		Amount:                   100,
		FundingSource:            WalletCreditSourcePayment,
		BalanceSnapshotAvailable: true,
		BalanceBefore:            400,
		BalanceAfter:             500,
		EntryType:                LedgerEntryTopUp,
		ReferenceType:            "topup",
		ReferenceId:              2,
		Reason:                   "cash topup",
		CreatedAt:                start + 10,
	}
	require.NoError(t, DB.Create(inPeriodTopUp).Error)

	cashConsumption := &BusinessConsumption{
		CompanyId:    company.Id,
		ProjectId:    project.Id,
		UserId:       customer.Id,
		TokenId:      token.Id,
		RequestId:    "req-cash-1",
		Quota:        100,
		VoucherQuota: 0,
		PaidQuota:    100,
		ChannelId:    1,
		ModelName:    "gpt-test",
		CreatedAt:    start + 20,
	}
	require.NoError(t, DB.Create(cashConsumption).Error)
	voucherConsumption := &BusinessConsumption{
		CompanyId:    company.Id,
		ProjectId:    project.Id,
		UserId:       customer.Id,
		TokenId:      token.Id,
		RequestId:    "req-voucher-1",
		Quota:        50,
		VoucherQuota: 50,
		PaidQuota:    0,
		ChannelId:    1,
		ModelName:    "claude-test",
		CreatedAt:    start + 30,
	}
	require.NoError(t, DB.Create(voucherConsumption).Error)

	voucher := &UserVoucher{
		GrantId:        1,
		UserId:         customer.Id,
		CompanyId:      company.Id,
		AmountQuota:    200,
		RemainingQuota: 150,
		UsedQuota:      50,
		ExpiresAt:      end + 86400,
		Status:         UserVoucherStatusActive,
		CreatedAt:      start + 15,
	}
	require.NoError(t, DB.Create(voucher).Error)
	revokedVoucher := &UserVoucher{
		GrantId:        2,
		UserId:         customer.Id,
		CompanyId:      company.Id,
		AmountQuota:    50,
		RemainingQuota: 50,
		UsedQuota:      0,
		ExpiresAt:      end + 86400,
		Status:         UserVoucherStatusRevoked,
		CreatedAt:      start + 35,
	}
	require.NoError(t, DB.Create(revokedVoucher).Error)
	require.NoError(t, DB.Create(&VoucherRedemption{
		RequestId:     "revoke:test",
		UserVoucherId: revokedVoucher.Id,
		UserId:        customer.Id,
		CompanyId:     company.Id,
		Quota:         -50,
		EntryType:     VoucherRedemptionRevoke,
		CreatedAt:     start + 40,
	}).Error)

	channel := &Channel{Name: "primary-channel", Key: "test-channel-key"}
	require.NoError(t, DB.Create(channel).Error)
	member := &User{Username: "bob", Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 0, AffCode: "billing-bob"}
	require.NoError(t, DB.Create(member).Error)

	logs := []*Log{
		{
			UserId:    customer.Id,
			CreatedAt: start + 25,
			Type:      LogTypeConsume,
			ModelName: "glm-test",
			Quota:     60,
			Other:     `{"cash_quota":60}`,
			ChannelId: channel.Id,
			RequestId: "log-customer-consume",
		},
		{
			UserId:    customer.Id,
			CreatedAt: start + 26,
			Type:      LogTypeRefund,
			ModelName: "glm-test",
			Quota:     10,
			ChannelId: channel.Id,
			RequestId: "log-customer-refund",
		},
		{
			UserId:    member.Id,
			CreatedAt: start + 27,
			Type:      LogTypeConsume,
			ModelName: "gpt-test",
			Quota:     40,
			Other:     `{}`,
			ChannelId: channel.Id,
			RequestId: "log-member-consume",
		},
		{
			UserId:    customer.Id,
			CreatedAt: start + 28,
			Type:      LogTypeConsume,
			ModelName: "voucher-covered",
			Quota:     100,
			Other:     `{"cash_quota":0,"voucher_quota":100}`,
			ChannelId: channel.Id,
			RequestId: "log-voucher-covered",
		},
	}
	require.NoError(t, DB.Create(logs).Error)

	report, err := GetBillingReport(BillingReportFilter{StartAt: start, EndAt: end})
	require.NoError(t, err)
	require.Len(t, report.Users, 2)
	require.Len(t, report.Companies, 1)
	require.Len(t, report.Channels, 1)

	customerBill := findUserBill(t, report, customer.Id)
	assert.Equal(t, customer.Username, customerBill.Username)
	assert.Equal(t, int64(50), customerBill.TotalConsumption)
	assert.Equal(t, int64(450), customerBill.ClosingBalance)
	require.Len(t, customerBill.Events, 3)
	assert.Equal(t, "现金充值", customerBill.Events[0].Type)
	assert.Equal(t, int64(500), customerBill.Events[0].BalanceAfter)
	assert.Equal(t, "现金消费", customerBill.Events[1].Type)
	assert.Equal(t, int64(-60), customerBill.Events[1].Amount)
	assert.Equal(t, "退款", customerBill.Events[2].Type)
	assert.Equal(t, int64(10), customerBill.Events[2].Amount)
	assert.Equal(t, int64(450), customerBill.Events[2].BalanceAfter)

	memberBill := findUserBill(t, report, member.Id)
	assert.Equal(t, int64(40), memberBill.TotalConsumption)
	assert.Equal(t, int64(-40), memberBill.ClosingBalance)

	companyBill := report.Companies[0]
	assert.Equal(t, company.Id, companyBill.CompanyId)
	assert.Equal(t, customer.Username, companyBill.OwnerUsername)
	assert.Equal(t, int64(100), companyBill.TotalConsumption)
	assert.Equal(t, int64(50), companyBill.VoucherConsumption)
	assert.Equal(t, int64(400), companyBill.ClosingBalance)
	assert.Equal(t, int64(150), companyBill.VoucherBalance)
	eventTypes := make([]string, 0, len(companyBill.Events))
	for _, event := range companyBill.Events {
		eventTypes = append(eventTypes, event.Type)
	}
	assert.Contains(t, eventTypes, "现金充值")
	assert.Contains(t, eventTypes, "现金消费")
	assert.Contains(t, eventTypes, "代金券充值")
	assert.Contains(t, eventTypes, "代金券消费")
	assert.Contains(t, eventTypes, "余额调整")
	revokeSeen := false
	for _, event := range companyBill.Events {
		if event.Type == "现金消费" {
			assert.Equal(t, "Production", event.ProjectName)
			assert.Equal(t, "proj-key", event.TokenNames)
			assert.Equal(t, int64(-100), event.Amount)
		}
		if event.Type == "代金券消费" {
			assert.Equal(t, int64(-50), event.VoucherAmount)
		}
		if event.Type == "代金券充值" && event.VoucherAmount == 200 {
			assert.Equal(t, int64(200), event.VoucherAmount)
		}
		if event.Type == "余额调整" && event.VoucherAmount == -50 {
			revokeSeen = true
		}
	}
	assert.True(t, revokeSeen, "voucher revoke must appear as a voucher adjustment row")

	channelBill := report.Channels[0]
	assert.Equal(t, channel.Id, channelBill.ChannelId)
	assert.Equal(t, "primary-channel", channelBill.ChannelName)
	assert.Equal(t, int64(190), channelBill.TotalConsumption)
	require.Len(t, channelBill.Events, 4)

	userOnly, err := GetBillingReport(BillingReportFilter{
		StartAt: start,
		EndAt:   end,
		UserId:  customer.Id,
		Reports: []string{BillingReportTypeUser},
	})
	require.NoError(t, err)
	require.Len(t, userOnly.Users, 1)
	assert.Empty(t, userOnly.Companies)
	assert.Empty(t, userOnly.Channels)
}

func findUserBill(t *testing.T, report *BillingReport, userId int) *BillingReportUserBill {
	t.Helper()
	for _, bill := range report.Users {
		if bill.UserId == userId {
			return bill
		}
	}
	require.FailNow(t, "user bill not found", "user id %d", userId)
	return nil
}

func TestGetBillingReportScopesByOwnerAndCompany(t *testing.T) {
	_, _, customer, company, _ := setupBusinessFixture(t, 400)
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local).Unix()
	end := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local).Unix()

	other := &User{Username: "other-owner", Password: "x", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "other-owner"}
	require.NoError(t, DB.Create(other).Error)
	otherCompany := &Company{Name: "Other Enterprise", OwnerUserId: other.Id}
	require.NoError(t, DB.Create(otherCompany).Error)
	otherProject := &BusinessProject{CompanyId: otherCompany.Id, Name: "Other Project", OwnerUserId: other.Id, Status: BusinessProjectStatusEnabled}
	require.NoError(t, DB.Create(otherProject).Error)

	require.NoError(t, DB.Create(&BusinessConsumption{
		CompanyId: otherCompany.Id, ProjectId: otherProject.Id, UserId: other.Id, TokenId: 9001,
		RequestId: "other-cash", Quota: 777, PaidQuota: 777, ModelName: "other-model", CreatedAt: start + 10,
	}).Error)
	require.NoError(t, DB.Create(&BalanceLedger{
		CompanyId: company.Id, UserId: customer.Id, Amount: 100, BalanceSnapshotAvailable: true,
		BalanceBefore: 400, BalanceAfter: 500, EntryType: LedgerEntryTopUp, FundingSource: WalletCreditSourcePayment,
		ReferenceType: "topup", ReferenceId: 91, CreatedAt: start + 20,
	}).Error)
	require.NoError(t, DB.Create(&BalanceLedger{
		CompanyId: otherCompany.Id, UserId: other.Id, Amount: 300, BalanceSnapshotAvailable: true,
		BalanceBefore: 0, BalanceAfter: 300, EntryType: LedgerEntryTopUp, FundingSource: WalletCreditSourcePayment,
		ReferenceType: "topup", ReferenceId: 92, CreatedAt: start + 20,
	}).Error)

	self, err := GetBillingReport(BillingReportFilter{
		StartAt: start, EndAt: end,
		UserId: customer.Id, OwnerUserId: customer.Id,
		Reports: []string{BillingReportTypeUser, BillingReportTypeCompany},
	})
	require.NoError(t, err)
	require.Len(t, self.Users, 1)
	assert.Equal(t, customer.Id, self.Users[0].UserId)
	require.Len(t, self.Companies, 1)
	assert.Equal(t, company.Id, self.Companies[0].CompanyId)
	assert.Empty(t, self.Channels)

	salesScoped, err := GetBillingReport(BillingReportFilter{
		StartAt: start, EndAt: end,
		CompanyId: otherCompany.Id,
		Reports:   []string{BillingReportTypeCompany},
	})
	require.NoError(t, err)
	assert.Empty(t, salesScoped.Users)
	assert.Empty(t, salesScoped.Channels)
	require.Len(t, salesScoped.Companies, 1)
	assert.Equal(t, otherCompany.Id, salesScoped.Companies[0].CompanyId)
	assert.Equal(t, int64(777), salesScoped.Companies[0].TotalConsumption)
}
