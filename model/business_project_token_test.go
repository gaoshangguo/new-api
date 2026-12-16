package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateBusinessProjectTokenBindsOwnedAndCapsManagerUnlimited(t *testing.T) {
	entryActor, _, customer, _, project := setupBusinessFixture(t, common.MaxQuota)

	// The platform manager provisions the key, so it must land on the customer's
	// wallet rather than the manager's own.
	token, err := CreateBusinessProjectToken(project.Id, BusinessProjectTokenCreateInput{
		Name:           "provisioned",
		UnlimitedQuota: false,
		RemainQuota:    500,
	}, entryActor)
	require.NoError(t, err)
	assert.Equal(t, customer.Id, token.UserId)
	assert.Equal(t, project.Id, token.ProjectId)
	assert.Equal(t, 500, token.RemainQuota)
	// The plaintext key must never reach the console response.
	assert.Contains(t, token.Key, "*")

	// An unlimited key on the customer's wallet is only allowed under a project
	// budget cap, otherwise the manager could grant unbounded spend.
	_, err = CreateBusinessProjectToken(project.Id, BusinessProjectTokenCreateInput{
		Name:           "unbounded",
		UnlimitedQuota: true,
	}, entryActor)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "budget cap")

	require.NoError(t, DB.Model(&BusinessProject{}).Where("id = ?", project.Id).Update("budget_quota", 1000).Error)
	unlimited, err := CreateBusinessProjectToken(project.Id, BusinessProjectTokenCreateInput{
		Name:           "capped-unlimited",
		UnlimitedQuota: true,
	}, entryActor)
	require.NoError(t, err)
	assert.True(t, unlimited.UnlimitedQuota)

	// Disabled projects must not accept new keys.
	require.NoError(t, DB.Model(&BusinessProject{}).Where("id = ?", project.Id).Update("status", BusinessProjectStatusDisabled).Error)
	_, err = CreateBusinessProjectToken(project.Id, BusinessProjectTokenCreateInput{Name: "disabled"}, entryActor)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "disabled")
}

func TestUnbindBusinessProjectTokenDetachesBindingAndReleasesHolds(t *testing.T) {
	entryActor, _, customer, _, project := setupBusinessFixture(t, common.MaxQuota)
	project.BudgetQuota = 1000
	require.NoError(t, DB.Model(&BusinessProject{}).Where("id = ?", project.Id).Update("budget_quota", project.BudgetQuota).Error)
	token := createBusinessProjectRuntimeToken(t, project, customer, entryActor)

	require.NoError(t, ReserveBusinessProjectBudget(token.Id, customer.Id, "unbind-request", 40))
	var held int64
	require.NoError(t, DB.Model(&BusinessProjectBudgetReservation{}).
		Where("token_id = ? AND status = ?", token.Id, projectBudgetReservationStatusReserved).
		Count(&held).Error)
	require.EqualValues(t, 1, held)

	// A key bound to project A cannot be unbound through project B.
	other := &BusinessProject{CompanyId: project.CompanyId, Name: "Other", OwnerUserId: customer.Id, Status: BusinessProjectStatusEnabled}
	require.NoError(t, CreateBusinessProject(other, entryActor))
	require.Error(t, UnbindBusinessProjectToken(other.Id, token.Id, "wrong project", entryActor))

	require.NoError(t, UnbindBusinessProjectToken(project.Id, token.Id, "mistyped key id", entryActor))

	var reloaded Token
	require.NoError(t, DB.First(&reloaded, token.Id).Error)
	assert.Zero(t, reloaded.ProjectId)

	// An outstanding hold can no longer resolve a project binding, so leaving it
	// reserved would consume project budget permanently.
	require.NoError(t, DB.Model(&BusinessProjectBudgetReservation{}).
		Where("token_id = ? AND status = ?", token.Id, projectBudgetReservationStatusReserved).
		Count(&held).Error)
	assert.EqualValues(t, 0, held)

	// Unbinding is idempotent-safe: the second attempt reports that the key is no
	// longer attached instead of silently succeeding.
	err := UnbindBusinessProjectToken(project.Id, token.Id, "repeat", entryActor)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not bound")
}

func TestListBusinessProjectTokenCandidatesOnlyOffersBindableKeys(t *testing.T) {
	entryActor, _, customer, _, project := setupBusinessFixture(t, common.MaxQuota)

	ownKey := &Token{UserId: customer.Id, Name: "customer-own", Key: "candidate-own-key-0001", Status: common.TokenStatusEnabled}
	require.NoError(t, DB.Create(ownKey).Error)
	foreignKey := &Token{UserId: entryActor.UserId, Name: "manager-own", Key: "candidate-foreign-key-0001", Status: common.TokenStatusEnabled}
	require.NoError(t, DB.Create(foreignKey).Error)

	candidates, err := ListBusinessProjectTokenCandidates(project.Id)
	require.NoError(t, err)
	ids := make([]int, 0, len(candidates))
	for _, candidate := range candidates {
		ids = append(ids, candidate.Id)
		assert.Contains(t, candidate.Key, "*")
	}
	assert.Contains(t, ids, ownKey.Id)
	assert.NotContains(t, ids, foreignKey.Id)

	// Once bound, the key stays selectable for this project but not for another.
	require.NoError(t, SetBusinessProjectToken(project.Id, ownKey.Id, "bind for candidate test", entryActor))
	other := &BusinessProject{CompanyId: project.CompanyId, Name: "Other", OwnerUserId: customer.Id, Status: BusinessProjectStatusEnabled}
	require.NoError(t, CreateBusinessProject(other, entryActor))
	otherCandidates, err := ListBusinessProjectTokenCandidates(other.Id)
	require.NoError(t, err)
	for _, candidate := range otherCandidates {
		assert.NotEqual(t, ownKey.Id, candidate.Id)
	}
}

func TestValidateBusinessProjectTokenOwnershipRejectsForeignAndDisabledProjects(t *testing.T) {
	entryActor, _, customer, _, project := setupBusinessFixture(t, common.MaxQuota)

	require.NoError(t, ValidateBusinessProjectTokenOwnership(project.Id, customer.Id))
	require.Error(t, ValidateBusinessProjectTokenOwnership(project.Id, entryActor.UserId))
	require.Error(t, ValidateBusinessProjectTokenOwnership(999999, customer.Id))

	require.NoError(t, DB.Model(&BusinessProject{}).Where("id = ?", project.Id).Update("status", BusinessProjectStatusDisabled).Error)
	err := ValidateBusinessProjectTokenOwnership(project.Id, customer.Id)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "disabled")
}

func TestListOwnedBusinessProjectsScopesToOwner(t *testing.T) {
	entryActor, _, customer, company, project := setupBusinessFixture(t, common.MaxQuota)
	other := &BusinessProject{CompanyId: company.Id, Name: "Second", OwnerUserId: customer.Id, Status: BusinessProjectStatusEnabled}
	require.NoError(t, CreateBusinessProject(other, entryActor))

	projects, err := ListOwnedBusinessProjects(customer.Id)
	require.NoError(t, err)
	ids := make([]int, 0, len(projects))
	for _, item := range projects {
		ids = append(ids, item.Id)
	}
	assert.Contains(t, ids, project.Id)
	assert.Contains(t, ids, other.Id)

	foreign, err := ListOwnedBusinessProjects(entryActor.UserId)
	require.NoError(t, err)
	assert.Empty(t, foreign)
}
