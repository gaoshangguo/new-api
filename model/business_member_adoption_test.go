package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func placeholderActor() BusinessActor {
	return BusinessActor{UserId: 1, Username: "root", RoleSnapshot: "system:100", IP: "127.0.0.1"}
}

// Registration provisions a "<username>的企业" placeholder for every new account.
// Membership rejects an owner, so without adoption almost no real account could
// ever be added as a member.
func TestReplaceCompanyMembersAdoptsEmptyPlaceholderEnterprise(t *testing.T) {
	entryActor, _, _, company, _ := setupBusinessFixture(t, 0)
	member := createRosterTestUser(t, "placeholder-member")
	placeholder := &Company{Name: "placeholder-member的企业", OwnerUserId: member.Id}
	require.NoError(t, CreateCompany(placeholder, entryActor))

	members, err := ReplaceCompanyMembers(company.Id, []int{member.Id}, "invited to the real customer", placeholderActor())
	require.NoError(t, err)
	require.Len(t, members, 2)
	assert.Equal(t, member.Id, members[1].UserId)

	// The placeholder is retired, not deleted: statements and ledgers keep
	// resolving its id.
	var retired Company
	require.NoError(t, DB.Unscoped().First(&retired, placeholder.Id).Error)
	assert.True(t, retired.DeletedAt.Valid)
	var active int64
	require.NoError(t, DB.Model(&Company{}).Where("id = ?", placeholder.Id).Count(&active).Error)
	assert.Zero(t, active, "an adopted placeholder disappears from listings")

	// The adoption is auditable.
	var audit BusinessAuditEvent
	require.NoError(t, DB.Where("action = ? AND resource_id = ?", "company.placeholder.adopt", placeholder.Id).
		Order("id desc").First(&audit).Error)
	assert.Contains(t, audit.AfterValue, "\"member_user_id\"")
	assert.Equal(t, placeholderActor().UserId, audit.ActorUserId)
}

// A placeholder that already carries business data belongs to a real customer:
// joining another enterprise must be rejected instead of silently discarding it.
func TestReplaceCompanyMembersRejectsNonEmptyEnterpriseOwner(t *testing.T) {
	entryActor, _, _, company, _ := setupBusinessFixture(t, 0)
	otherOwner := createRosterTestUser(t, "real-owner")
	otherCompany := &Company{Name: "Real Enterprise", OwnerUserId: otherOwner.Id}
	require.NoError(t, CreateCompany(otherCompany, entryActor))
	require.NoError(t, DB.Create(&BusinessProject{
		CompanyId: otherCompany.Id, Name: "live project", OwnerUserId: otherOwner.Id,
		Status: BusinessProjectStatusEnabled,
	}).Error)

	_, err := ReplaceCompanyMembers(company.Id, []int{otherOwner.Id}, "try to merge a real customer", placeholderActor())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already owns an enterprise")

	// The real enterprise must survive untouched.
	var survivor Company
	require.NoError(t, DB.Unscoped().First(&survivor, otherCompany.Id).Error)
	assert.False(t, survivor.DeletedAt.Valid)
}

// A balance movement alone makes an enterprise a real customer even when it has
// no projects: adopting it would orphan the money trail.
func TestAdoptablePlaceholderRequiresNoBalanceData(t *testing.T) {
	entryActor, _, _, _, _ := setupBusinessFixture(t, 0)
	owner := createRosterTestUser(t, "funded-owner")
	funded := &Company{Name: "Funded Enterprise", OwnerUserId: owner.Id}
	require.NoError(t, CreateCompany(funded, entryActor))

	adoptable, err := isAdoptablePlaceholderCompany(DB, funded.Id)
	require.NoError(t, err)
	assert.True(t, adoptable)

	require.NoError(t, DB.Create(&BalanceLedger{
		CompanyId: funded.Id, UserId: owner.Id, Amount: 1000,
		EntryType: LedgerEntryTopUp, ReferenceType: "topup", ReferenceId: 9,
	}).Error)
	adoptable, err = isAdoptablePlaceholderCompany(DB, funded.Id)
	require.NoError(t, err)
	assert.False(t, adoptable, "a credited enterprise is a real customer")
}

// The candidate list must flag an adoptable placeholder so the console can offer
// the account instead of showing it as unavailable.
func TestSearchCompanyUserCandidatesFlagsAdoptablePlaceholder(t *testing.T) {
	entryActor, _, _, _, _ := setupBusinessFixture(t, 0)
	owner := createRosterTestUser(t, "flagged-owner")
	require.NoError(t, CreateCompany(&Company{Name: "flagged-owner的企业", OwnerUserId: owner.Id}, entryActor))

	candidates, err := SearchCompanyUserCandidates("flagged-owner", 10)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.True(t, candidates[0].IsOwner)
	assert.True(t, candidates[0].AdoptablePlaceholder)

	require.NoError(t, DB.Create(&BusinessConsumption{
		CompanyId: candidates[0].CompanyId, UserId: owner.Id, TokenId: 1,
		RequestId: "flagged-request", Quota: 10, ModelName: "gpt-test",
	}).Error)
	candidates, err = SearchCompanyUserCandidates("flagged-owner", 10)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.False(t, candidates[0].AdoptablePlaceholder, "usage makes it a real customer")
}
