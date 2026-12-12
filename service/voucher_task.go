package service

import (
	"context"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
)

const (
	defaultVoucherMaintenanceIntervalMinutes = 60
	minVoucherMaintenanceIntervalMinutes     = 15
	maxVoucherMaintenanceIntervalMinutes     = 7 * 24 * 60

	defaultBillingStatementIntervalMinutes = 24 * 60
	minBillingStatementIntervalMinutes     = 60
)

// voucherMaintenanceHandler expires overdue batches and compensates orphaned
// reservations. Both are customer-facing money: an expired batch that stays
// "active" would still be spendable, and a crashed request would hold rebate
// quota forever, so the scan is registered as a scheduled system task rather
// than an ad-hoc cron.
type voucherMaintenanceHandler struct{}

func init() {
	RegisterSystemTaskHandler(voucherMaintenanceHandler{})
}

func (voucherMaintenanceHandler) Type() string {
	return model.SystemTaskTypeVoucherMaintenance
}

func (voucherMaintenanceHandler) Enabled() bool {
	return common.GetEnvOrDefaultBool("VOUCHER_MAINTENANCE_TASK_ENABLED", true)
}

func (voucherMaintenanceHandler) Interval() time.Duration {
	minutes := common.GetEnvOrDefault("VOUCHER_MAINTENANCE_TASK_INTERVAL_MINUTES", defaultVoucherMaintenanceIntervalMinutes)
	if minutes < minVoucherMaintenanceIntervalMinutes {
		minutes = minVoucherMaintenanceIntervalMinutes
	}
	if minutes > maxVoucherMaintenanceIntervalMinutes {
		minutes = maxVoucherMaintenanceIntervalMinutes
	}
	return time.Duration(minutes) * time.Minute
}

func (voucherMaintenanceHandler) NewPayload() any {
	return nil
}

func (voucherMaintenanceHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	expired, expireErr := model.ExpireUserVouchers(common.GetTimestamp())
	if expireErr != nil {
		failSystemTask(task, runnerID, expireErr)
		return
	}
	compensated, compensateErr := model.CompensateOrphanVoucherReservations(common.GetTimestamp())
	if compensateErr != nil {
		failSystemTask(task, runnerID, compensateErr)
		return
	}
	summary := map[string]any{
		"expired_vouchers":            expired,
		"compensated_reservations":    compensated,
		"voucher_maintenance_scanned": true,
	}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, summary, ""); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("voucher maintenance task %s failed to persist result: %v", task.TaskID, err))
	}
}

// billingStatementHandler generates the previous month's per-customer statement.
// Regenerating a draft is safe (it overwrites); a confirmed statement is frozen
// inside GenerateBillingStatement so an invoiced period cannot silently change.
type billingStatementHandler struct{}

func init() {
	RegisterSystemTaskHandler(billingStatementHandler{})
}

func (billingStatementHandler) Type() string {
	return model.SystemTaskTypeBillingStatement
}

func (billingStatementHandler) Enabled() bool {
	return common.GetEnvOrDefaultBool("BILLING_STATEMENT_TASK_ENABLED", true)
}

func (billingStatementHandler) Interval() time.Duration {
	minutes := common.GetEnvOrDefault("BILLING_STATEMENT_TASK_INTERVAL_MINUTES", defaultBillingStatementIntervalMinutes)
	if minutes < minBillingStatementIntervalMinutes {
		minutes = minBillingStatementIntervalMinutes
	}
	return time.Duration(minutes) * time.Minute
}

func (billingStatementHandler) NewPayload() any {
	return nil
}

func (billingStatementHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	period, err := model.CurrentBillingStatementPeriod(time.Now())
	if err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	generated, err := model.GenerateBillingStatementsForPeriod(period)
	if err != nil {
		failSystemTask(task, runnerID, err)
		return
	}
	summary := map[string]any{
		"period":    period,
		"generated": generated,
	}
	if err := model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, summary, ""); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("billing statement task %s failed to persist result: %v", task.TaskID, err))
	}
}
