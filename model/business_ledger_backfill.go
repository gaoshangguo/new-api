package model

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// backfillBalanceLedgerCompany attributes ledger rows that were written before
// the customer's enterprise existed.
//
// A wallet credit is attributed to the enterprise that owns the wallet, but a
// personal account has no company at that moment, so the row keeps
// company_id = 0 forever. That made the business-workbench export empty for a
// customer who topped up before the enterprise was created: the company-scoped
// query filters by company_id, so those rows silently disappeared from the
// statements, the sales export and the customer's own company view.
//
// The predicate is deliberately narrow so the append-only contract is not
// weakened: only the attribution column of a personal row is filled, and only
// when the wallet owner has exactly one enterprise. Amounts, snapshots and row
// count are untouched, and a user with no company (or with several legacy
// companies, where the target is ambiguous) keeps company_id = 0.
func backfillBalanceLedgerCompany() error {
	var ownerIDs []int
	if err := DB.Model(&BalanceLedger{}).
		Where("company_id = 0").
		Distinct("user_id").
		Pluck("user_id", &ownerIDs).Error; err != nil {
		return fmt.Errorf("failed to scan unattributed balance ledger rows: %w", err)
	}
	if len(ownerIDs) == 0 {
		return nil
	}

	attributed := int64(0)
	for _, ownerID := range ownerIDs {
		if ownerID <= 0 {
			continue
		}
		var companies []Company
		if err := DB.Select("id").Where("owner_user_id = ?", ownerID).Limit(2).Find(&companies).Error; err != nil {
			return fmt.Errorf("failed to resolve the company of user %d: %w", ownerID, err)
		}
		if len(companies) != 1 {
			continue
		}
		// BalanceLedger rejects updates through its BeforeUpdate hook because the
		// ledger is append-only. This corrective write only fills an attribution
		// column, so it must bypass the hook explicitly rather than relax it.
		result := DB.Session(&gorm.Session{SkipHooks: true}).
			Model(&BalanceLedger{}).
			Where("user_id = ? AND company_id = 0", ownerID).
			Update("company_id", companies[0].Id)
		if result.Error != nil {
			return fmt.Errorf("failed to attribute balance ledger rows of user %d: %w", ownerID, result.Error)
		}
		attributed += result.RowsAffected
	}
	if attributed > 0 {
		common.SysLog(fmt.Sprintf("attributed %d balance ledger rows to their owner enterprise", attributed))
	}
	return nil
}
