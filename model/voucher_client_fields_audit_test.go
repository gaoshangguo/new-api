package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The grant payload is bound straight from client JSON, so every field the
// server owns (id, status, audit columns, timestamps) must be overwritten rather
// than trusted. Otherwise a caller can squat primary keys or backdate the
// record that finance signatures rely on.
func TestCreateVoucherGrantIgnoresClientOwnedFields(t *testing.T) {
	entry, _, company := setupVoucherFixture(t)
	const squattedId = 987654
	backdated := common.GetTimestamp() - 10*365*24*3600

	grant := &VoucherGrant{
		Id:                squattedId,
		CompanyId:         company.Id,
		BeneficiaryUserId: company.OwnerUserId,
		InputAmount:       decimal.NewFromFloat(1),
		Currency:          "USD",
		ExternalReference: "rebate-client-owned",
		Reason:            "monthly offline rebate",
		ExpiresAt:         voucherFixtureExpiry(48),
		CreatedBy:         entry.UserId,
		Status:            VoucherGrantStatusApproved,
		ApprovedBy:        entry.UserId,
		CreatedAt:         backdated,
		UpdatedAt:         backdated,
	}
	require.NoError(t, CreateVoucherGrant(grant, entry))

	var stored VoucherGrant
	require.NoError(t, DB.Where("external_reference = ?", "rebate-client-owned").First(&stored).Error)
	assert.NotEqual(t, squattedId, stored.Id, "client must not choose the grant id")
	assert.Equal(t, VoucherGrantStatusPending, stored.Status, "a new grant is always pending")
	assert.Zero(t, stored.ApprovedBy, "a new grant has no approver")
	assert.Greater(t, stored.CreatedAt, backdated, "server timestamp must win")
}
