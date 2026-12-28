package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createRosterTestUser(t *testing.T, username string) *User {
	t.Helper()
	user := &User{Username: username, Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: username + "-aff"}
	require.NoError(t, DB.Create(user).Error)
	return user
}

// 平台管理账户代建客户：所有者与成员在同一次事务内落库。
func TestCreateCompanyWithRosterBindsOwnerAndMembers(t *testing.T) {
	entryActor, _, _, _, _ := setupBusinessFixture(t, 0)
	owner := createRosterTestUser(t, "roster-owner")
	member := createRosterTestUser(t, "roster-member")

	company := &Company{Name: "Roster Enterprise", OwnerUserId: owner.Id}
	require.NoError(t, CreateCompanyWithRoster(company, 0, "", []int{member.Id}, entryActor))
	require.NotZero(t, company.Id)

	members, err := ListCompanyMembers(company.Id)
	require.NoError(t, err)
	require.Len(t, members, 2)
	assert.True(t, members[0].IsOwner)
	assert.Equal(t, owner.Id, members[0].UserId)
	assert.False(t, members[1].IsOwner)
	assert.Equal(t, member.Id, members[1].UserId)
}

// 勾选一个已有业务数据（这里用项目代表）的企业所有者时必须整体回滚，不能留下没有成员的半成品客户。
func TestCreateCompanyWithRosterRejectsNonEmptyEnterpriseOwner(t *testing.T) {
	entryActor, _, _, _, _ := setupBusinessFixture(t, 0)
	owner := createRosterTestUser(t, "rollback-owner")
	occupied := createRosterTestUser(t, "occupied-owner")
	occupiedCompany := &Company{Name: "Occupied Enterprise", OwnerUserId: occupied.Id}
	require.NoError(t, CreateCompany(occupiedCompany, entryActor))
	require.NoError(t, DB.Create(&BusinessProject{
		CompanyId: occupiedCompany.Id, Name: "live project", OwnerUserId: occupied.Id,
		Status: BusinessProjectStatusEnabled,
	}).Error)

	company := &Company{Name: "Rollback Enterprise", OwnerUserId: owner.Id}
	err := CreateCompanyWithRoster(company, 0, "", []int{occupied.Id}, entryActor)
	require.Error(t, err)

	var companyCount int64
	require.NoError(t, DB.Model(&Company{}).Where("name = ?", "Rollback Enterprise").Count(&companyCount).Error)
	assert.Zero(t, companyCount)
	var memberCount int64
	require.NoError(t, DB.Model(&CompanyMember{}).Where("user_id = ?", occupied.Id).Count(&memberCount).Error)
	assert.Zero(t, memberCount)

	// 有业务数据的企业不能被收编，必须保持可用。
	var survived Company
	require.NoError(t, DB.Unscoped().First(&survived, occupiedCompany.Id).Error)
	assert.False(t, survived.DeletedAt.Valid)
}

// 注册自动创建的空白企业可以在建企勾选成员时被收编，否则几乎所有真实账号都无法成为成员。
func TestCreateCompanyWithRosterAdoptsEmptyPlaceholderOwner(t *testing.T) {
	entryActor, _, _, _, _ := setupBusinessFixture(t, 0)
	owner := createRosterTestUser(t, "adopting-owner")
	member := createRosterTestUser(t, "adopting-member")
	placeholder := &Company{Name: "adopting-member的企业", OwnerUserId: member.Id}
	require.NoError(t, CreateCompany(placeholder, entryActor))

	company := &Company{Name: "Adopting Enterprise", OwnerUserId: owner.Id}
	require.NoError(t, CreateCompanyWithRoster(company, 0, "", []int{member.Id}, entryActor))

	members, err := ListCompanyMembers(company.Id)
	require.NoError(t, err)
	require.Len(t, members, 2)
	assert.Equal(t, member.Id, members[1].UserId)

	var retired Company
	require.NoError(t, DB.Unscoped().First(&retired, placeholder.Id).Error)
	assert.True(t, retired.DeletedAt.Valid)
}

// 成员更新是整体替换语义，并保留所有者；成员不能跨企业重复绑定。
func TestReplaceCompanyMembersReplacesRosterAndRejectsCrossCompanyMember(t *testing.T) {
	entryActor, _, _, company, _ := setupBusinessFixture(t, 0)
	first := createRosterTestUser(t, "roster-first")
	second := createRosterTestUser(t, "roster-second")
	other := createRosterTestUser(t, "other-owner")
	otherCompany := &Company{Name: "Other Enterprise", OwnerUserId: other.Id}
	require.NoError(t, CreateCompany(otherCompany, entryActor))

	members, err := ReplaceCompanyMembers(company.Id, []int{first.Id, second.Id}, "initial team", entryActor)
	require.NoError(t, err)
	require.Len(t, members, 3)
	assert.True(t, members[0].IsOwner)

	members, err = ReplaceCompanyMembers(company.Id, []int{second.Id}, "team shrunk", entryActor)
	require.NoError(t, err)
	require.Len(t, members, 2)
	assert.Equal(t, second.Id, members[1].UserId)

	_, err = ReplaceCompanyMembers(otherCompany.Id, []int{second.Id}, "steal member", entryActor)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already belongs to another enterprise")
}

// 成员更新理由缺失时拒绝写库，保证审计记录完整。
func TestReplaceCompanyMembersRequiresReason(t *testing.T) {
	entryActor, _, _, company, _ := setupBusinessFixture(t, 0)
	member := createRosterTestUser(t, "reason-member")

	_, err := ReplaceCompanyMembers(company.Id, []int{member.Id}, "  ", entryActor)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reason is required")
}

// 候选人搜索要回显账号当前归属，避免运营重复勾选已占用账号。
func TestSearchCompanyUserCandidatesReportsCurrentBinding(t *testing.T) {
	entryActor, _, customer, company, _ := setupBusinessFixture(t, 0)
	createRosterTestUser(t, "candidate-free")
	member := createRosterTestUser(t, "candidate-bound")
	hostOwner := createRosterTestUser(t, "member-host")
	hostCompany := &Company{Name: "Member Host Enterprise", OwnerUserId: hostOwner.Id}
	require.NoError(t, CreateCompany(hostCompany, entryActor))
	_, err := ReplaceCompanyMembers(hostCompany.Id, []int{member.Id}, "bind member", entryActor)
	require.NoError(t, err)

	candidates, err := SearchCompanyUserCandidates("candidate-free", 10)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.Zero(t, candidates[0].CompanyId)
	assert.False(t, candidates[0].IsOwner)

	candidates, err = SearchCompanyUserCandidates("candidate-bound", 10)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.Equal(t, hostCompany.Id, candidates[0].CompanyId)
	assert.Equal(t, "Member Host Enterprise", candidates[0].CompanyName)
	assert.False(t, candidates[0].IsOwner)

	candidates, err = SearchCompanyUserCandidates(customer.Username, 10)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.Equal(t, company.Id, candidates[0].CompanyId)
	assert.True(t, candidates[0].IsOwner)
}
