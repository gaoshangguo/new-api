package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Finance hands these statements to the customer, so the export resolves the
// enterprise name next to the id. An unresolvable id must degrade to a missing
// entry (the caller falls back to the id) instead of failing the whole export.
func TestCompanyNamesByIdsResolvesAndToleratesUnknown(t *testing.T) {
	setupPaidQuotaMigrationFixture(t)

	known := &Company{Name: "Export Name Co " + common.GetUUID(), OwnerUserId: 1}
	require.NoError(t, DB.Create(known).Error)

	names, err := CompanyNamesByIds([]int{known.Id, 999999})
	require.NoError(t, err)
	assert.Equal(t, known.Name, names[known.Id])
	_, unknownPresent := names[999999]
	assert.False(t, unknownPresent, "an unknown id is simply absent so the caller can fall back")

	empty, err := CompanyNamesByIds(nil)
	require.NoError(t, err)
	assert.Empty(t, empty)
}
