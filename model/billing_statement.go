package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

const (
	BillingStatementStatusDraft     = "draft"
	BillingStatementStatusConfirmed = "confirmed"
)

// BillingStatement is the monthly per-customer settlement. It is generated from
// BusinessConsumption only: that projection lives in the primary database, is
// append-only, and carries the voucher/cash split. Log rows live in LOG_DB
// (possibly ClickHouse with a TTL) and cannot carry company attribution, and the
// voucher redemption ledger is best-effort relative to consumption, so neither
// can be a settlement source.
type BillingStatement struct {
	Id                  int     `json:"id"`
	CompanyId           int     `json:"company_id" gorm:"uniqueIndex:idx_billing_statement_period,priority:1;index"`
	Period              string  `json:"period" gorm:"size:7;uniqueIndex:idx_billing_statement_period,priority:2"`
	PeriodStart         int64   `json:"period_start"`
	PeriodEnd           int64   `json:"period_end"`
	TotalUsageQuota     int64   `json:"total_usage_quota"`
	VoucherQuota        int64   `json:"voucher_quota"`
	PaidQuota           int64   `json:"paid_quota"`
	ExpiredVoucherQuota int64   `json:"expired_voucher_quota"`
	DiscrepancyQuota    int64   `json:"discrepancy_quota"`
	CostQuota           int64   `json:"cost_quota"`
	GrossMarginQuota    int64   `json:"gross_margin_quota"`
	CostRatio           float64 `json:"cost_ratio"`
	Status              string  `json:"status" gorm:"size:16;index"`
	GeneratedAt         int64   `json:"generated_at"`
	ConfirmedAt         int64   `json:"confirmed_at"`
	ConfirmedBy         int     `json:"confirmed_by"`
}

func (*BillingStatement) TableName() string {
	return "billing_statements"
}

// BillingStatementPeriodRange converts a YYYY-MM period to its local-time
// boundaries. The end is exclusive; callers query with created_at < PeriodEnd so
// a row created exactly at midnight on the 1st belongs to the new period only.
func BillingStatementPeriodRange(period string) (int64, int64, error) {
	parsed, err := time.ParseInLocation("2006-01", strings.TrimSpace(period), time.Local)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid billing period %q, expected YYYY-MM", period)
	}
	return parsed.Unix(), parsed.AddDate(0, 1, 0).Unix(), nil
}

// CurrentBillingStatementPeriod reports the last completed local month.
func CurrentBillingStatementPeriod(now time.Time) (string, error) {
	if now.IsZero() {
		now = time.Now()
	}
	firstOfMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return firstOfMonth.AddDate(0, -1, 0).Format("2006-01"), nil
}

// statementCostRatio reads the configured gross-margin cost factor. The same
// operations.cost_ratio option feeds the live operations overview, so a
// statement and the dashboard cannot disagree.
func statementCostRatio() float64 {
	const defaultCostRatio = 0.6
	raw, ok := common.OptionMap["operations.cost_ratio"]
	if !ok || raw == "" {
		return defaultCostRatio
	}
	ratio, err := strconv.ParseFloat(raw, 64)
	if err != nil || ratio < 0 || ratio > 1 {
		return defaultCostRatio
	}
	return ratio
}

// GenerateBillingStatement builds (or rebuilds) one company's statement. A
// confirmed statement is immutable: re-running the job for a confirmed period
// returns the stored row instead of recomputing it, because a customer may
// already have been invoiced from it.
func GenerateBillingStatement(companyId int, period string) (*BillingStatement, error) {
	if companyId <= 0 {
		return nil, errors.New("invalid company id")
	}
	start, end, err := BillingStatementPeriodRange(period)
	if err != nil {
		return nil, err
	}
	if _, err := GetBusinessCompany(companyId); err != nil {
		return nil, err
	}

	statement := &BillingStatement{}
	err = DB.Transaction(func(tx *gorm.DB) error {
		var existing BillingStatement
		err := tx.Where("company_id = ? AND period = ?", companyId, period).First(&existing).Error
		if err == nil && existing.Status == BillingStatementStatusConfirmed {
			statement = &existing
			return nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var totals struct {
			Usage   int64
			Voucher int64
			Paid    int64
		}
		if err := tx.Model(&BusinessConsumption{}).
			Select("COALESCE(SUM(quota), 0) AS usage, COALESCE(SUM(voucher_quota), 0) AS voucher, COALESCE(SUM(paid_quota), 0) AS paid").
			Where("company_id = ? AND created_at >= ? AND created_at < ?", companyId, start, end).
			Scan(&totals).Error; err != nil {
			return err
		}

		expiredVoucher, err := expiredVoucherQuotaByCompany(tx, companyId, start, end)
		if err != nil {
			return err
		}
		voucherLedger, err := voucherConsumedQuotaByCompany(tx, companyId, start, end)
		if err != nil {
			return err
		}

		costRatio := statementCostRatio()
		record := BillingStatement{
			CompanyId:           companyId,
			Period:              period,
			PeriodStart:         start,
			PeriodEnd:           end,
			TotalUsageQuota:     totals.Usage,
			VoucherQuota:        totals.Voucher,
			PaidQuota:           totals.Paid,
			ExpiredVoucherQuota: expiredVoucher,
			// A nonzero discrepancy means the voucher pool spent quota that never
			// reached the consumption projection; it is surfaced, never absorbed.
			DiscrepancyQuota: voucherLedger - totals.Voucher,
			CostRatio:        costRatio,
			CostQuota:        int64(float64(totals.Usage) * costRatio),
			Status:           BillingStatementStatusDraft,
			GeneratedAt:      common.GetTimestamp(),
		}
		record.GrossMarginQuota = record.PaidQuota - record.CostQuota

		if err == nil && existing.Id > 0 {
			record.Id = existing.Id
			if err := tx.Model(&BillingStatement{}).Where("id = ?", existing.Id).Updates(map[string]interface{}{
				"period_start":          record.PeriodStart,
				"period_end":            record.PeriodEnd,
				"total_usage_quota":     record.TotalUsageQuota,
				"voucher_quota":         record.VoucherQuota,
				"paid_quota":            record.PaidQuota,
				"expired_voucher_quota": record.ExpiredVoucherQuota,
				"discrepancy_quota":     record.DiscrepancyQuota,
				"cost_ratio":            record.CostRatio,
				"cost_quota":            record.CostQuota,
				"gross_margin_quota":    record.GrossMarginQuota,
				"status":                BillingStatementStatusDraft,
				"generated_at":          record.GeneratedAt,
			}).Error; err != nil {
				return err
			}
			statement = &record
			return nil
		}
		if err := tx.Create(&record).Error; err != nil {
			return err
		}
		statement = &record
		return nil
	})
	if err != nil {
		return nil, err
	}
	return statement, nil
}

// ConfirmBillingStatement freezes a statement. Once confirmed, the period is
// closed: the generator refuses to recompute it.
func ConfirmBillingStatement(id int, actor BusinessActor) (*BillingStatement, error) {
	if id <= 0 || !actor.valid() {
		return nil, errors.New("statement and actor are required")
	}
	var statement BillingStatement
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).First(&statement, id).Error; err != nil {
			return err
		}
		if statement.Status == BillingStatementStatusConfirmed {
			return nil
		}
		update := tx.Model(&BillingStatement{}).
			Where("id = ? AND status = ?", id, BillingStatementStatusDraft).
			Updates(map[string]interface{}{
				"status":       BillingStatementStatusConfirmed,
				"confirmed_at": common.GetTimestamp(),
				"confirmed_by": actor.UserId,
			})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return errors.New("statement is not in draft status")
		}
		statement.Status = BillingStatementStatusConfirmed
		statement.ConfirmedAt = common.GetTimestamp()
		statement.ConfirmedBy = actor.UserId
		return createBusinessAuditEvent(tx, actor, "finance.statement.confirm", "billing_statement", id, statement.Period, nil, statement)
	})
	if err != nil {
		return nil, err
	}
	return &statement, nil
}

type BillingStatementFilter struct {
	CompanyId int
	Period    string
	Status    string
}

func ListBillingStatements(filter BillingStatementFilter, startIdx, pageSize int) ([]*BillingStatement, int64, error) {
	query := DB.Model(&BillingStatement{}).Order("period desc, company_id asc")
	if filter.CompanyId > 0 {
		query = query.Where("company_id = ?", filter.CompanyId)
	}
	if filter.Period != "" {
		query = query.Where("period = ?", filter.Period)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]*BillingStatement, 0)
	if err := query.Limit(pageSize).Offset(startIdx).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GenerateBillingStatementsForPeriod produces statements for every enterprise
// that has consumption in the period, plus enterprises that only issued
// vouchers. Read-only for enterprises with no activity at all.
func GenerateBillingStatementsForPeriod(period string) (int, error) {
	start, end, err := BillingStatementPeriodRange(period)
	if err != nil {
		return 0, err
	}
	companyIds := make([]int, 0)
	if err := DB.Model(&BusinessConsumption{}).
		Distinct("company_id").
		Where("created_at >= ? AND created_at < ?", start, end).
		Pluck("company_id", &companyIds).Error; err != nil {
		return 0, err
	}
	voucherCompanyIds := make([]int, 0)
	if err := DB.Model(&UserVoucher{}).
		Distinct("company_id").
		Where("expires_at >= ? AND expires_at < ?", start, end).
		Pluck("company_id", &voucherCompanyIds).Error; err != nil {
		return 0, err
	}
	seen := make(map[int]struct{}, len(companyIds)+len(voucherCompanyIds))
	generated := 0
	for _, group := range [][]int{companyIds, voucherCompanyIds} {
		for _, companyId := range group {
			if companyId <= 0 {
				continue
			}
			if _, ok := seen[companyId]; ok {
				continue
			}
			seen[companyId] = struct{}{}
			if _, err := GenerateBillingStatement(companyId, period); err != nil {
				common.SysError(fmt.Sprintf("billing statement generation failed (company=%d, period=%s): %v", companyId, period, err))
				continue
			}
			generated++
		}
	}
	return generated, nil
}

// ListBillingStatementsForExport returns up to maxRows statements for CSV
// export, mirroring the ledger/consumption export caps.
func ListBillingStatementsForExport(filter BillingStatementFilter, maxRows int) ([]*BillingStatement, error) {
	if maxRows <= 0 || maxRows > 10000 {
		maxRows = 10000
	}
	query := DB.Model(&BillingStatement{}).Order("period desc, company_id asc").Limit(maxRows)
	if filter.CompanyId > 0 {
		query = query.Where("company_id = ?", filter.CompanyId)
	}
	if filter.Period != "" {
		query = query.Where("period = ?", filter.Period)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	items := make([]*BillingStatement, 0)
	if err := query.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// CompanyNamesByIds resolves enterprise display names for a set of ids. Finance
// delivers statements to customers, and a bare numeric id is not deliverable, so
// the export carries the name next to it. Unknown ids are simply absent from the
// map; the caller falls back to the id.
func CompanyNamesByIds(ids []int) (map[int]string, error) {
	names := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	type row struct {
		Id   int
		Name string
	}
	rows := make([]row, 0, len(ids))
	// Unscoped: statements outlive the company record, so a soft-deleted customer
	// must still surface its legal name instead of rendering a bare id.
	if err := DB.Unscoped().Model(&Company{}).
		Select("id", "name").
		Where("id IN ?", ids).
		Find(&rows).Error; err != nil {
		return names, err
	}
	for _, item := range rows {
		names[item.Id] = item.Name
	}
	return names, nil
}
