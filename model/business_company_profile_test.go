package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A sales user is assigned a customer, not the platform. Letting them edit the
// company profile must not become a way to lift the platform's rate limits or
// move the billing wallet, but the commercial profile itself has to be editable
// or a wrong legal name can only be fixed by a platform manager.
func TestUpdateCompanyProfileKeepsPlatformControls(t *testing.T) {
	entryActor, _, customer, company, _ := setupBusinessFixture(t, 0)

	company.RateLimitRPM = 60
	company.RateLimitTPM = 120000
	company.MaxConcurrentRequests = 4
	company.Contacts = `[{"name":"Platform contact","phone":"010-11110000"}]`
	require.NoError(t, UpdateCompany(company, &CompanyAdminFields{
		RateLimitFields: RateLimitFields{
			RPM: &company.RateLimitRPM, TPM: &company.RateLimitTPM,
			MaxConcurrentRequests: &company.MaxConcurrentRequests,
		},
		Contacts: &company.Contacts,
	}, entryActor))

	salesUpdate := Company{
		Id:                    company.Id,
		Name:                  "Renamed Enterprise",
		CreditCode:            "91310000MA1FL00000",
		ContactName:           "New Contact",
		ContactEmail:          "billing@example.com",
		ContactPhone:          "021-55550000",
		InvoiceRemark:         "VAT special invoice",
		RateLimitRPM:          0,
		RateLimitTPM:          0,
		MaxConcurrentRequests: 0,
	}
	require.NoError(t, UpdateCompanyProfile(&salesUpdate, entryActor))

	var persisted Company
	require.NoError(t, DB.First(&persisted, company.Id).Error)
	assert.Equal(t, "Renamed Enterprise", persisted.Name)
	assert.Equal(t, "91310000MA1FL00000", persisted.CreditCode)
	assert.Equal(t, "New Contact", persisted.ContactName)
	assert.Equal(t, "billing@example.com", persisted.ContactEmail)
	assert.Equal(t, "021-55550000", persisted.ContactPhone)
	assert.Equal(t, "VAT special invoice", persisted.InvoiceRemark)

	// Platform controls and wallet ownership stay untouched even though the
	// caller sent zeros for them.
	assert.Equal(t, 60, persisted.RateLimitRPM)
	assert.Equal(t, int64(120000), persisted.RateLimitTPM)
	assert.Equal(t, 4, persisted.MaxConcurrentRequests)
	assert.Equal(t, customer.Id, persisted.OwnerUserId)
	// The contacts blob is not part of the sales form, so an omitted field must
	// keep the platform value instead of clearing it.
	assert.Equal(t, `[{"name":"Platform contact","phone":"010-11110000"}]`, persisted.Contacts)

	var audit BusinessAuditEvent
	require.NoError(t, DB.Where("action = ? AND resource_id = ?", "company.update", company.Id).
		Order("id desc").First(&audit).Error)
	assert.Equal(t, entryActor.UserId, audit.ActorUserId)
}

// The sales path shares the profile writer, so it must inherit the ownership
// guard rather than silently allowing a wallet transfer.
func TestUpdateCompanyProfileRejectsOwnerChange(t *testing.T) {
	entryActor, _, _, company, _ := setupBusinessFixture(t, 0)
	replacement := &User{Username: "profile-new-owner", Password: "password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "profile-new-owner-aff"}
	require.NoError(t, DB.Create(replacement).Error)

	update := Company{Id: company.Id, Name: company.Name, OwnerUserId: replacement.Id}
	err := UpdateCompanyProfile(&update, entryActor)
	require.ErrorContains(t, err, "owner cannot be changed")

	var persisted Company
	require.NoError(t, DB.First(&persisted, company.Id).Error)
	assert.Equal(t, company.OwnerUserId, persisted.OwnerUserId)
}
