package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupMemberConsumptionFixture(t *testing.T) (BusinessActor, *User, *Company, *User) {
	t.Helper()
	entryActor, _, customer, company, _ := setupBusinessFixture(t, 1000)
	require.NoError(t, DB.AutoMigrate(&BusinessMemberConsumption{}))
	member := &User{
		Username: "enterprise-member", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Quota: 5000, AffCode: "enterprise-member",
	}
	require.NoError(t, DB.Create(member).Error)
	_, err := ReplaceCompanyMembers(company.Id, []int{member.Id}, "roster for member usage", entryActor)
	require.NoError(t, err)
	// The roster is cached so the consume path does not query it per request; a
	// test that skips the invalidation would silently assert against the cache.
	InvalidateMemberRosterCache()
	t.Cleanup(InvalidateMemberRosterCache)
	return entryActor, customer, company, member
}

// A member pays from their own wallet, so their usage must not enter the
// enterprise consumption projection: that table is what the customer is billed
// for and what the statement and budget read.
func TestMemberConsumptionIsProjectedSeparatelyFromCompanyConsumption(t *testing.T) {
	_, _, company, member := setupMemberConsumptionFixture(t)
	personalToken := &Token{UserId: member.Id, Name: "personal-key", Key: "member-personal-key", Status: common.TokenStatusEnabled}
	require.NoError(t, DB.Create(personalToken).Error)

	require.NoError(t, RecordBusinessMemberConsumption(RecordBusinessMemberConsumptionParams{
		RequestId: "member-request-1",
		UserId:    member.Id,
		TokenId:   personalToken.Id,
		Quota:     900,
		ModelName: "gpt-4o",
	}))
	// A replayed log must not double count the same request.
	require.NoError(t, RecordBusinessMemberConsumption(RecordBusinessMemberConsumptionParams{
		RequestId: "member-request-1",
		UserId:    member.Id,
		TokenId:   personalToken.Id,
		Quota:     900,
		ModelName: "gpt-4o",
	}))

	var memberRows int64
	require.NoError(t, DB.Model(&BusinessMemberConsumption{}).Where("company_id = ?", company.Id).Count(&memberRows).Error)
	assert.EqualValues(t, 1, memberRows)

	summary, err := GetCompanyMemberConsumptionSummary(company.Id, 30, 20)
	require.NoError(t, err)
	assert.EqualValues(t, 900, summary.TotalQuota)
	assert.Equal(t, 1, summary.MemberCount)
	require.Len(t, summary.Members, 1)
	assert.Equal(t, member.Id, summary.Members[0].UserId)

	// The enterprise itself was never charged, so its own consumption and its
	// "credits last 30 days" must stay untouched.
	var companyRows int64
	require.NoError(t, DB.Model(&BusinessConsumption{}).Where("company_id = ?", company.Id).Count(&companyRows).Error)
	assert.Zero(t, companyRows)
	usage, err := GetCompanyUsageSummary(company.Id)
	require.NoError(t, err)
	assert.Zero(t, usage.Last30DaysQuota)
}

// Usage billed to a project token is already recorded as enterprise consumption,
// so the member projection must skip it or the same money would appear twice.
func TestMemberConsumptionSkipsProjectTokens(t *testing.T) {
	entryActor, _, company, member := setupMemberConsumptionFixture(t)
	project := &BusinessProject{CompanyId: company.Id, Name: "Member project", OwnerUserId: member.Id, Status: BusinessProjectStatusEnabled}
	// A project always belongs to the company owner; this fixture only needs a
	// project id so the token below looks project-bound.
	project.OwnerUserId = company.OwnerUserId
	require.NoError(t, CreateBusinessProject(project, entryActor))
	token := &Token{UserId: member.Id, Name: "project-key", Key: "member-project-key", Status: common.TokenStatusEnabled}
	require.NoError(t, DB.Create(token).Error)
	require.NoError(t, DB.Model(&Token{}).Where("id = ?", token.Id).Update("project_id", project.Id).Error)

	require.NoError(t, RecordBusinessMemberConsumption(RecordBusinessMemberConsumptionParams{
		RequestId: "project-request-1",
		UserId:    member.Id,
		TokenId:   token.Id,
		Quota:     300,
		ModelName: "gpt-4o",
	}))

	var count int64
	require.NoError(t, DB.Model(&BusinessMemberConsumption{}).Count(&count).Error)
	assert.Zero(t, count)
}

// A non-member spends their own wallet, so nothing should be attributed to the
// enterprise they are not part of.
func TestMemberConsumptionIgnoresNonMembers(t *testing.T) {
	setupMemberConsumptionFixture(t)
	outsider := &User{
		Username: "outsider", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Quota: 100, AffCode: "outsider",
	}
	require.NoError(t, DB.Create(outsider).Error)
	token := &Token{UserId: outsider.Id, Name: "outsider-key", Key: "outsider-key-0001", Status: common.TokenStatusEnabled}
	require.NoError(t, DB.Create(token).Error)

	require.NoError(t, RecordBusinessMemberConsumption(RecordBusinessMemberConsumptionParams{
		RequestId: "outsider-request", UserId: outsider.Id, TokenId: token.Id, Quota: 50, ModelName: "gpt-4o",
	}))

	var count int64
	require.NoError(t, DB.Model(&BusinessMemberConsumption{}).Count(&count).Error)
	assert.Zero(t, count)
}

// Editing the roster must invalidate the cached mapping, otherwise the next
// request of a removed member still lands in the enterprise report.
func TestCompanyMemberRosterUpdateInvalidatesProjectionCache(t *testing.T) {
	entryActor, _, company, member := setupMemberConsumptionFixture(t)
	companyID, ok := memberRoster.companyOf(member.Id)
	require.True(t, ok)
	require.Equal(t, company.Id, companyID)

	_, err := ReplaceCompanyMembers(company.Id, nil, "remove the member", entryActor)
	require.NoError(t, err)
	_, ok = memberRoster.companyOf(member.Id)
	assert.False(t, ok)

	var members int64
	require.NoError(t, DB.Model(&CompanyMember{}).Where("company_id = ?", company.Id).Count(&members).Error)
	assert.Zero(t, members)
}

// A wallet-less enterprise has nothing to report, and the summary must not fail
// for it: the sales panel relies on an empty summary to show its empty state.
func TestCompanyMemberConsumptionSummaryIsEmptyWithoutRows(t *testing.T) {
	_, _, company, _ := setupMemberConsumptionFixture(t)
	summary, err := GetCompanyMemberConsumptionSummary(company.Id, 30, 20)
	require.NoError(t, err)
	assert.Equal(t, 30, summary.Days)
	assert.Zero(t, summary.TotalQuota)
	assert.Zero(t, summary.MemberCount)
}

var _ = gorm.ErrRecordNotFound
