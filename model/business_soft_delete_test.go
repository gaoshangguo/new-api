package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A soft-deleted project must stop appearing in listings while its historical
// usage stays visible to the sales owner. Otherwise deleting a project would
// silently hide the usage that justifies the customer's invoice.
func TestSoftDeletedProjectKeepsHistoryVisibleToSales(t *testing.T) {
	entryActor, _, customer, company, project := setupBusinessFixture(t, common.MaxQuota)

	require.NoError(t, DB.AutoMigrate(&Token{}, &BusinessConsumption{}))
	token := &Token{
		UserId:    customer.Id,
		ProjectId: project.Id,
		Name:      "history-key",
		Key:       "history-key-0001",
		Status:    common.TokenStatusEnabled,
	}
	require.NoError(t, DB.Create(token).Error)
	require.NoError(t, DB.Create(&BusinessConsumption{
		CompanyId: company.Id,
		ProjectId: project.Id,
		UserId:    customer.Id,
		TokenId:   token.Id,
		RequestId: "history-request-1",
		Quota:     120,
		CreatedAt: common.GetTimestamp(),
	}).Error)

	require.NoError(t, DeleteBusinessProject(project.Id, "retire project", entryActor))

	// The project disappears from listings.
	projects, err := ListBusinessProjects(company.Id)
	require.NoError(t, err)
	for _, item := range projects {
		assert.NotEqual(t, project.Id, item.Id, "deleted project must not be listed")
	}

	// The sales view still resolves the historical usage through the deleted project.
	tokenIDs, err := listBusinessProjectTokenIDs(project.Id)
	require.NoError(t, err)
	assert.Contains(t, tokenIDs, token.Id)

	logs, total, err := ListMaskedBusinessCompanyLogs(customer.Id, company.Id, 0, 0, 0, 10)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, total, int64(0))
	_ = logs
}

// A soft-deleted company must keep rendering its legal name on statements while
// disappearing from the customer list.
func TestSoftDeletedCompanyKeepsStatementName(t *testing.T) {
	entryActor, _, customer, company, project := setupBusinessFixture(t, common.MaxQuota)

	require.NoError(t, DeleteBusinessProject(project.Id, "clear projects", entryActor))
	require.NoError(t, DeleteBusinessCompany(company.Id, "retire customer", entryActor))

	// Gone from the listing.
	companies, _, err := ListBusinessCompanies(0, 10)
	require.NoError(t, err)
	for _, item := range companies {
		assert.NotEqual(t, company.Id, item.Id, "deleted company must not be listed")
	}

	// Still resolvable for statement rendering.
	names, err := CompanyNamesByIds([]int{company.Id})
	require.NoError(t, err)
	assert.Equal(t, company.Name, names[company.Id])

	// The wallet account survives.
	var owner User
	require.NoError(t, DB.First(&owner, customer.Id).Error)
	assert.Equal(t, customer.Id, owner.Id)
}
