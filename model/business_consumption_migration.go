package model

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// backfillBusinessConsumptionPaidQuota converts pre-voucher consumption rows to
// the cash/voucher split. BusinessConsumption rejects every update through its
// BeforeUpdate hook, so the write MUST bypass hooks; a normal Update would fail
// the migration, and leaving the column at 0 would make paid_quota based budget
// checks treat every historical project as having consumed nothing.
//
// The predicate is self-limiting: a row is only rewritten when both split
// columns are still zero. That keeps the backfill idempotent on restart and
// preserves legitimate fully-voucher rows (quota > 0, paid = 0, voucher > 0).
func backfillBusinessConsumptionPaidQuota() error {
	result := DB.Session(&gorm.Session{SkipHooks: true}).
		Model(&BusinessConsumption{}).
		Where("paid_quota = 0 AND voucher_quota = 0 AND quota <> 0").
		Update("paid_quota", gorm.Expr("quota"))
	if result.Error != nil {
		return fmt.Errorf("failed to backfill business consumption paid quota: %w", result.Error)
	}
	if result.RowsAffected > 0 {
		common.SysLog(fmt.Sprintf("backfilled paid_quota for %d business consumption rows", result.RowsAffected))
	}
	return nil
}
