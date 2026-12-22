package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupVoucherFixture prepares the voucher tables and returns an approver actor
// plus a beneficiary who owns one enterprise.
func setupVoucherFixture(t *testing.T) (BusinessActor, BusinessActor, *Company) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(
		&Company{},
		&CompanyMember{},
		&BusinessProject{},
		&CustomerAssignment{},
		&BalanceLedger{},
		&BusinessConsumption{},
		&BusinessAuditEvent{},
		&VoucherGrant{},
		&UserVoucher{},
		&VoucherRedemption{},
	))
	for _, table := range []interface{}{
		&VoucherRedemption{},
		&UserVoucher{},
		&VoucherGrant{},
		&BusinessConsumption{},
		&BalanceLedger{},
		&CustomerAssignment{},
		&CompanyMember{},
		&BusinessProject{},
		&Company{},
		&BusinessAuditEvent{},
		&Token{},
		&User{},
	} {
		require.NoError(t, DB.Session(&gorm.Session{AllowGlobalUpdate: true, SkipHooks: true}).Unscoped().Delete(table).Error)
	}

	entry := &User{Username: "voucher-entry", Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "voucher-entry"}
	approver := &User{Username: "voucher-approver", Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "voucher-approver"}
	customer := &User{Username: "voucher-customer", Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "voucher-customer"}
	require.NoError(t, DB.Create(entry).Error)
	require.NoError(t, DB.Create(approver).Error)
	require.NoError(t, DB.Create(customer).Error)

	company := &Company{Name: "Voucher Enterprise", OwnerUserId: customer.Id}
	require.NoError(t, CreateCompany(company, BusinessActor{UserId: approver.Id, Username: approver.Username}))
	return BusinessActor{UserId: entry.Id, Username: entry.Username, RoleSnapshot: "business:finance_entry", IP: "127.0.0.1"},
		BusinessActor{UserId: approver.Id, Username: approver.Username, RoleSnapshot: "business:finance_approver", IP: "127.0.0.1"},
		company
}

// createApprovedVoucher records one rebate and approves it, returning the batch.
func createApprovedVoucher(t *testing.T, entry, approver BusinessActor, company *Company, quota int, expiresAt int64) *UserVoucher {
	t.Helper()
	grant := &VoucherGrant{
		CompanyId:         company.Id,
		BeneficiaryUserId: company.OwnerUserId,
		InputAmount:       decimal.NewFromFloat(float64(quota) / common.QuotaPerUnit),
		Currency:          "USD",
		ExternalReference: "rebate-" + common.GetUUID(),
		Reason:            "monthly offline rebate",
		Note:              "finance calculated offline",
		ExpiresAt:         expiresAt,
		CreatedBy:         entry.UserId,
	}
	require.NoError(t, CreateVoucherGrant(grant, entry))
	voucher, err := ApproveVoucherGrant(grant.Id, approver)
	require.NoError(t, err)
	return voucher
}

func voucherFixtureExpiry(hours int64) int64 {
	return common.GetTimestamp() + hours*3600
}

// 发券单必须经过独立审批才能变成券实例，且券金额不进入钱包余额。
func TestVoucherGrantRequiresIndependentApproval(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	var ownerBefore User
	require.NoError(t, DB.First(&ownerBefore, company.OwnerUserId).Error)

	grant := &VoucherGrant{
		CompanyId:         company.Id,
		BeneficiaryUserId: company.OwnerUserId,
		InputAmount:       decimal.NewFromInt(2),
		Currency:          "USD",
		ExternalReference: "rebate-single",
		Reason:            "Q4 rebate",
		ExpiresAt:         voucherFixtureExpiry(24),
		CreatedBy:         entry.UserId,
	}
	require.NoError(t, CreateVoucherGrant(grant, entry))
	require.Equal(t, VoucherGrantStatusPending, grant.Status)
	assert.Equal(t, int(2*common.QuotaPerUnit), grant.AmountQuota)

	// 录入者不能自己审批。
	_, err := ApproveVoucherGrant(grant.Id, entry)
	require.Error(t, err)

	voucher, err := ApproveVoucherGrant(grant.Id, approver)
	require.NoError(t, err)
	assert.Equal(t, grant.AmountQuota, voucher.AmountQuota)
	assert.Equal(t, grant.AmountQuota, voucher.RemainingQuota)
	assert.Equal(t, UserVoucherStatusActive, voucher.Status)

	// 钱包余额不受影响：券是独立资金池。
	var ownerAfter User
	require.NoError(t, DB.First(&ownerAfter, company.OwnerUserId).Error)
	assert.Equal(t, ownerBefore.Quota, ownerAfter.Quota)
}

// 人民币录券必须按汇率折算成额度：否则一张 ¥730 的券会按 730×QuotaPerUnit
// 发出去，等于 ¥5329 的返点，放大 7.3 倍。
func TestVoucherGrantConvertsCurrencyByExchangeRate(t *testing.T) {
	entry, _, company := setupVoucherFixture(t)
	previous := *operation_setting.GetGeneralSetting()
	previousRate := operation_setting.USDExchangeRate
	operation_setting.USDExchangeRate = 7.3
	t.Cleanup(func() {
		*operation_setting.GetGeneralSetting() = previous
		operation_setting.USDExchangeRate = previousRate
	})

	cnyGrant := &VoucherGrant{
		CompanyId:         company.Id,
		BeneficiaryUserId: company.OwnerUserId,
		InputAmount:       decimal.NewFromInt(730),
		Currency:          "CNY",
		ExternalReference: "rebate-cny",
		Reason:            "Q1 rebate in CNY",
		ExpiresAt:         voucherFixtureExpiry(24),
		CreatedBy:         entry.UserId,
	}
	require.NoError(t, CreateVoucherGrant(cnyGrant, entry))
	assert.Equal(t, int(100*common.QuotaPerUnit), cnyGrant.AmountQuota,
		"¥730 at 7.3 CNY/USD is 100 USD of credit, not 730")

	usdGrant := &VoucherGrant{
		CompanyId:         company.Id,
		BeneficiaryUserId: company.OwnerUserId,
		InputAmount:       decimal.NewFromInt(100),
		Currency:          "USD",
		ExternalReference: "rebate-usd",
		Reason:            "Q1 rebate in USD",
		ExpiresAt:         voucherFixtureExpiry(24),
		CreatedBy:         entry.UserId,
	}
	require.NoError(t, CreateVoucherGrant(usdGrant, entry))
	assert.Equal(t, cnyGrant.AmountQuota, usdGrant.AmountQuota,
		"the same money must produce the same quota regardless of entry currency")

	// An unknown currency cannot be converted, and silently falling back to the
	// USD ratio would repeat the overpayment under a different label.
	unknown := &VoucherGrant{
		CompanyId:         company.Id,
		BeneficiaryUserId: company.OwnerUserId,
		InputAmount:       decimal.NewFromInt(10),
		Currency:          "JPY",
		ExternalReference: "rebate-jpy",
		Reason:            "unsupported currency",
		ExpiresAt:         voucherFixtureExpiry(24),
		CreatedBy:         entry.UserId,
	}
	err := CreateVoucherGrant(unknown, entry)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported voucher currency")
}

// 同一张线下返点凭证不能被录入两次，否则返点会被重复记账。
func TestVoucherGrantRejectsDuplicateExternalReference(t *testing.T) {
	entry, _, company := setupVoucherFixture(t)
	build := func() *VoucherGrant {
		return &VoucherGrant{
			CompanyId:         company.Id,
			BeneficiaryUserId: company.OwnerUserId,
			InputAmount:       decimal.NewFromInt(1),
			ExternalReference: "rebate-duplicate",
			Reason:            "rebate",
			ExpiresAt:         voucherFixtureExpiry(24),
			CreatedBy:         entry.UserId,
		}
	}
	require.NoError(t, CreateVoucherGrant(build(), entry))
	err := CreateVoucherGrant(build(), entry)
	require.ErrorIs(t, err, ErrVoucherExternalDuplicate)
}

// 部分抵扣：券不足时只扣可用部分，剩余交给现金来源。
func TestReserveVoucherCoversWhatItCan(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 300, voucherFixtureExpiry(48))

	reserved, allocations, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-partial", 1000)
	require.NoError(t, err)
	assert.Equal(t, 300, reserved)
	require.Len(t, allocations, 1)
	assert.Equal(t, voucher.Id, allocations[0].UserVoucherId)

	reloaded, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Zero(t, reloaded.RemainingQuota)
	assert.Equal(t, UserVoucherStatusExhausted, reloaded.Status)
}

// 先到期先用：两张券按 expires_at 升序被消耗。
func TestReserveVoucherSpendsEarliestExpiryFirst(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	early := createApprovedVoucher(t, entry, approver, company, 200, voucherFixtureExpiry(24))
	late := createApprovedVoucher(t, entry, approver, company, 500, voucherFixtureExpiry(24*30))

	reserved, allocations, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-order", 400)
	require.NoError(t, err)
	assert.Equal(t, 400, reserved)
	require.Len(t, allocations, 2)
	assert.Equal(t, early.Id, allocations[0].UserVoucherId)
	assert.Equal(t, 200, allocations[0].Quota)
	assert.Equal(t, late.Id, allocations[1].UserVoucherId)
	assert.Equal(t, 200, allocations[1].Quota)
}

// 结算退还按占用反序，保证先到期的券仍是最终被消耗的那张。
func TestSettleVoucherRefundsInReverseReservationOrder(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	early := createApprovedVoucher(t, entry, approver, company, 200, voucherFixtureExpiry(24))
	late := createApprovedVoucher(t, entry, approver, company, 500, voucherFixtureExpiry(24*30))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-settle", 400)
	require.NoError(t, err)

	share, err := SettleVoucher(company.OwnerUserId, company.Id, "req-settle", 250)
	require.NoError(t, err)
	assert.Equal(t, 250, share)

	earlyReloaded, err := GetVoucherBalanceOfBatch(early.Id)
	require.NoError(t, err)
	assert.Zero(t, earlyReloaded.RemainingQuota, "先到期的券应被保留消耗")

	lateReloaded, err := GetVoucherBalanceOfBatch(late.Id)
	require.NoError(t, err)
	// 长券 500 中被占用 200，退还 150 后剩 450：总消耗 = 早券 200 + 长券 50 = 250。
	assert.Equal(t, 450, lateReloaded.RemainingQuota, "多扣的额度应从最晚到期的券退回")
}

// 上游超量：结算时补扣券。
func TestSettleVoucherReservesMoreWhenChargeExceedsHold(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	createApprovedVoucher(t, entry, approver, company, 1000, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-over", 400)
	require.NoError(t, err)

	share, err := SettleVoucher(company.OwnerUserId, company.Id, "req-over", 700)
	require.NoError(t, err)
	assert.Equal(t, 700, share)
}

// 同一请求重复结算/退款必须幂等，不能多扣或多退。
func TestVoucherSettlementAndRefundAreIdempotent(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 500, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-idem", 300)
	require.NoError(t, err)
	// 重放预扣不追加占用。
	replayed, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-idem", 300)
	require.NoError(t, err)
	assert.Equal(t, 300, replayed)
	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, 200, balance.RemainingQuota)

	first, err := SettleVoucher(company.OwnerUserId, company.Id, "req-idem", 300)
	require.NoError(t, err)
	second, err := SettleVoucher(company.OwnerUserId, company.Id, "req-idem", 300)
	require.NoError(t, err)
	assert.Equal(t, first, second)

	// 已结算的请求不允许再退款，否则会把已花掉的券退回来。
	require.NoError(t, RefundVoucher("req-idem"))
	balance, err = GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, 200, balance.RemainingQuota)
}

// 失败请求的券占用必须全额退回。
func TestRefundVoucherReturnsFullHold(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 600, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-refund", 400)
	require.NoError(t, err)
	require.NoError(t, RefundVoucher("req-refund"))

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, 600, balance.RemainingQuota)
	assert.Zero(t, balance.UsedQuota)
	assert.Equal(t, UserVoucherStatusActive, balance.Status)
}

// 过期券不可再用，但剩余额度保留以便对账；过期后不能被作废覆盖。
func TestExpiredVoucherIsFrozenWithRemainingQuota(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 800, voucherFixtureExpiry(48))

	// 手动把到期时间拨到过去再扫描，模拟跨过有效期。
	require.NoError(t, DB.Model(&UserVoucher{}).Where("id = ?", voucher.Id).
		Update("expires_at", common.GetTimestamp()-10).Error)
	expired, err := ExpireUserVouchers(common.GetTimestamp())
	require.NoError(t, err)
	assert.Equal(t, int64(1), expired)

	reloaded, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, UserVoucherStatusExpired, reloaded.Status)
	assert.Equal(t, 800, reloaded.RemainingQuota, "过期不冲回，剩余额度必须保留")

	_, err = RevokeUserVoucher(voucher.Id, "too late", approver)
	require.Error(t, err)

	reserved, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-expired", 100)
	require.NoError(t, err)
	assert.Zero(t, reserved)
}

// 孤儿占用补偿：只有 reserve 没有 settle/refund 的请求会被自动退回。
func TestCompensateOrphanVoucherReservations(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	voucher := createApprovedVoucher(t, entry, approver, company, 500, voucherFixtureExpiry(48))

	_, _, err := ReserveVoucher(company.OwnerUserId, company.Id, "req-orphan", 300)
	require.NoError(t, err)
	// 把占用时间前移，越过宽限期。
	require.NoError(t, DB.Session(&gorm.Session{SkipHooks: true}).
		Model(&VoucherRedemption{}).
		Where("request_id = ?", "req-orphan").
		Update("created_at", common.GetTimestamp()-7200-60).Error)

	compensated, err := CompensateOrphanVoucherReservations(common.GetTimestamp())
	require.NoError(t, err)
	assert.Equal(t, int64(1), compensated)

	balance, err := GetVoucherBalanceOfBatch(voucher.Id)
	require.NoError(t, err)
	assert.Equal(t, 500, balance.RemainingQuota)
}

// 券池企业内共享：其他企业不能花这张券。
func TestReserveVoucherRejectsAnotherCompany(t *testing.T) {
	entry, approver, company := setupVoucherFixture(t)
	createApprovedVoucher(t, entry, approver, company, 500, voucherFixtureExpiry(48))

	reserved, _, err := ReserveVoucher(company.OwnerUserId, company.Id+999, "req-other", 100)
	require.NoError(t, err)
	assert.Zero(t, reserved)
}
