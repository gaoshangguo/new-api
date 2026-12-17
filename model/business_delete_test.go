package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteBusinessProjectDetachesKeysAndReleasesHolds(t *testing.T) {
	entryActor, _, customer, _, project := setupBusinessFixture(t, common.MaxQuota)
	require.NoError(t, DB.Model(&BusinessProject{}).Where("id = ?", project.Id).Update("budget_quota", 1000).Error)

	token, err := CreateBusinessProjectToken(project.Id, BusinessProjectTokenCreateInput{
		Name: "proj-key", UnlimitedQuota: false, RemainQuota: 500,
	}, entryActor)
	require.NoError(t, err)

	require.NoError(t, ReserveBusinessProjectBudget(token.Id, customer.Id, "delete-request", 60))

	require.NoError(t, DeleteBusinessProject(project.Id, "customer churned", entryActor))

	// The key must survive: deleting a live credential would cut traffic silently.
	var reloaded Token
	require.NoError(t, DB.First(&reloaded, token.Id).Error)
	assert.Zero(t, reloaded.ProjectId, "key detaches instead of being deleted")
	assert.Equal(t, customer.Id, reloaded.UserId)

	// The project row is removed so it disappears from every listing; keys and
	// commercial records are what must survive.
	var projectCount int64
	require.NoError(t, DB.Model(&BusinessProject{}).Where("id = ?", project.Id).Count(&projectCount).Error)
	assert.Zero(t, projectCount)

	// No budget hold may stay frozen against a retired project.
	var reservationCount int64
	require.NoError(t, DB.Model(&BusinessProjectBudgetReservation{}).Where("project_id = ?", project.Id).Count(&reservationCount).Error)
	assert.Zero(t, reservationCount)
}

func TestDeleteBusinessProjectRefusesUnreconciledBudget(t *testing.T) {
	entryActor, _, customer, _, project := setupBusinessFixture(t, common.MaxQuota)
	require.NoError(t, DB.Model(&BusinessProject{}).Where("id = ?", project.Id).Update("budget_quota", 500).Error)

	token, err := CreateBusinessProjectToken(project.Id, BusinessProjectTokenCreateInput{
		Name: "over-budget", UnlimitedQuota: false, RemainQuota: 100,
	}, entryActor)
	require.NoError(t, err)
	require.NoError(t, ReserveBusinessProjectBudget(token.Id, customer.Id, "hold-1", 60))

	// Force the hold into the reconciliation state an over-budget settlement leaves.
	require.NoError(t, DB.Model(&BusinessProjectBudgetReservation{}).
		Where("project_id = ?", project.Id).
		Update("status", projectBudgetReservationStatusOverBudgetPendingReconcile).Error)

	err = DeleteBusinessProject(project.Id, "attempt while pending", entryActor)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reconciliation")

	// The project must remain intact after a refused delete.
	var projectCount int64
	require.NoError(t, DB.Model(&BusinessProject{}).Where("id = ?", project.Id).Count(&projectCount).Error)
	assert.EqualValues(t, 1, projectCount)
}

func TestDeleteBusinessCompanyRequiresEmptyProjects(t *testing.T) {
	entryActor, _, customer, company, project := setupBusinessFixture(t, common.MaxQuota)

	err := DeleteBusinessCompany(company.Id, "attempt with project", entryActor)
	require.ErrorIs(t, err, ErrCompanyHasProjects)

	var companyCount int64
	require.NoError(t, DB.Model(&Company{}).Where("id = ?", company.Id).Count(&companyCount).Error)
	assert.EqualValues(t, 1, companyCount)

	require.NoError(t, DeleteBusinessProject(project.Id, "clear projects", entryActor))
	require.NoError(t, DB.Where("company_id = ?", company.Id).Delete(&CompanyMember{}).Error)

	require.NoError(t, DeleteBusinessCompany(company.Id, "customer churned", entryActor))

	var after int64
	require.NoError(t, DB.Model(&Company{}).Where("id = ?", company.Id).Count(&after).Error)
	assert.Zero(t, after)

	// Members go with the company; the wallet account itself is untouched.
	var members int64
	require.NoError(t, DB.Model(&CompanyMember{}).Where("company_id = ?", company.Id).Count(&members).Error)
	assert.Zero(t, members)
	var owner User
	require.NoError(t, DB.First(&owner, customer.Id).Error)
	assert.Equal(t, customer.Id, owner.Id)
}

func TestUpdateBusinessProjectKeepsStatusWhenOmitted(t *testing.T) {
	entryActor, _, _, _, project := setupBusinessFixture(t, common.MaxQuota)
	require.Equal(t, BusinessProjectStatusEnabled, project.Status)

	// A partial update carries no status field. nil must preserve the stored
	// status; only an explicit pointer changes it.
	partial := *project
	partial.Status = 0
	partial.Name = "renamed"
	require.NoError(t, UpdateBusinessProject(&partial, nil, "rename only", entryActor))

	var reloaded BusinessProject
	require.NoError(t, DB.First(&reloaded, project.Id).Error)
	assert.Equal(t, "renamed", reloaded.Name)
	assert.Equal(t, BusinessProjectStatusEnabled, reloaded.Status)

	// An explicit disable must still be honoured.
	disabled := *project
	disabled.Name = "renamed"
	disabledStatus := BusinessProjectStatusDisabled
	require.NoError(t, UpdateBusinessProject(&disabled, &disabledStatus, "disable", entryActor))
	require.NoError(t, DB.First(&reloaded, project.Id).Error)
	assert.Equal(t, BusinessProjectStatusDisabled, reloaded.Status)
}
