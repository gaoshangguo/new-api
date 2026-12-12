package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func decimalFromQuota(quota int) decimal.Decimal {
	return decimal.NewFromFloat(float64(quota) / common.QuotaPerUnit)
}

func setupVoucherServiceFixture(t *testing.T) *model.Company {
	t.Helper()
	require.NoError(t, model.DB.AutoMigrate(
		&model.Company{}, &model.CompanyMember{}, &model.BusinessProject{},
		&model.CustomerAssignment{}, &model.BalanceLedger{}, &model.BusinessConsumption{},
		&model.BusinessAuditEvent{}, &model.VoucherGrant{}, &model.UserVoucher{},
		&model.VoucherRedemption{}, &model.User{}, &model.Token{},
	))
	owner := &model.User{Username: "svc-voucher-owner-" + common.GetUUID(), Password: "password",
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "svc-owner-" + common.GetUUID()}
	require.NoError(t, model.DB.Create(owner).Error)
	company := &model.Company{Name: "Svc Voucher Co " + common.GetUUID(), OwnerUserId: owner.Id}
	require.NoError(t, model.DB.Create(company).Error)
	return company
}

// A settle that legitimately pays nothing must not be reported as a voucher
// share. Cash was charged the whole amount, so UsedQuota has to see all of it.
func TestVoucherShareIsZeroAfterZeroSettlement(t *testing.T) {
	company := setupVoucherServiceFixture(t)
	info := &relaycommon.RelayInfo{
		UserId:                  company.OwnerUserId,
		VoucherCompanyId:        company.Id,
		VoucherPreConsumedQuota: 300,
	}

	// No voucher rows exist, so settlement completes with a zero share.
	share := SettleVoucherQuota(info, "req-zero-settle", 500)
	require.Zero(t, share)

	assert.Zero(t, VoucherShareOf(info, 500),
		"cash paid the whole charge, so no voucher share may be reported")
}

// A real settlement still reports exactly what the pool paid.
func TestVoucherShareReflectsSuccessfulSettlement(t *testing.T) {
	company := setupVoucherServiceFixture(t)
	owner := company.OwnerUserId

	entry := &model.User{Username: "svc-entry-" + common.GetUUID(), Password: "password",
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "svc-entry-" + common.GetUUID()}
	approver := &model.User{Username: "svc-appr-" + common.GetUUID(), Password: "password",
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "svc-appr-" + common.GetUUID()}
	require.NoError(t, model.DB.Create(entry).Error)
	require.NoError(t, model.DB.Create(approver).Error)

	grant := &model.VoucherGrant{
		CompanyId:         company.Id,
		BeneficiaryUserId: owner,
		InputAmount:       decimalFromQuota(600),
		Currency:          "USD",
		ExternalReference: "svc-rebate-" + common.GetUUID(),
		Reason:            "offline rebate",
		ExpiresAt:         common.GetTimestamp() + 48*3600,
		CreatedBy:         entry.Id,
	}
	require.NoError(t, model.CreateVoucherGrant(grant, model.BusinessActor{UserId: entry.Id, Username: entry.Username}))
	_, err := model.ApproveVoucherGrant(grant.Id, model.BusinessActor{UserId: approver.Id, Username: approver.Username})
	require.NoError(t, err)

	info := &relaycommon.RelayInfo{UserId: owner, VoucherCompanyId: company.Id}
	_, _, err = model.ReserveVoucher(owner, company.Id, "req-real-settle", 400)
	require.NoError(t, err)
	info.VoucherPreConsumedQuota = 400

	share := SettleVoucherQuota(info, "req-real-settle", 250)
	assert.Equal(t, 250, share)
	assert.Equal(t, 250, VoucherShareOf(info, 250),
		"the settled share is what the pool actually paid")
}
