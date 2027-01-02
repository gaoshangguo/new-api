package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const billingReportDateFormat = "2006-01-02"

// Bound concurrent workbook builds on this process. Billing reports aggregate
// several high-volume tables and build an in-memory xlsx workbook, so an
// unthrottled burst of exports could exhaust memory or database connections.
var billingReportExportSlots = make(chan struct{}, 2)

// ExportFinanceBillingReport generates the FoxMaas multi-sheet workbook for
// finance users across all users, enterprise customers and upstream channels.
func ExportFinanceBillingReport(c *gin.Context) {
	filter, err := billingReportFilterFromQuery(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	writeBillingReport(c, filter, "finance.billing_report.export", map[string]interface{}{
		"company_id": filter.CompanyId,
		"user_id":    filter.UserId,
		"channel_id": filter.ChannelId,
		"reports":    filter.Reports,
	})
}

// ExportMyBillingReport lets a customer account export its own user bill and,
// when it owns an enterprise, that enterprise's bill. Server-side scope is
// forced to the caller so query parameters cannot widen the data.
func ExportMyBillingReport(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	filter, err := billingReportFilterFromQuery(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if len(filter.Reports) == 0 {
		filter.Reports = []string{model.BillingReportTypeUser, model.BillingReportTypeCompany}
	}
	for _, reportType := range filter.Reports {
		if reportType == model.BillingReportTypeChannel {
			common.ApiError(c, errors.New("channel billing report is not available for customer accounts"))
			return
		}
	}
	filter.UserId = userId
	filter.OwnerUserId = userId
	filter.CompanyId = 0
	filter.ChannelId = 0
	writeBillingReport(c, filter, "customer.billing_report.export", map[string]interface{}{
		"reports": filter.Reports,
	})
}

// ExportSalesCustomerBillingReport exports the enterprise customer bill for one
// assigned customer. The company scope is resolved from the active assignment,
// matching every other sales-scoped export.
func ExportSalesCustomerBillingReport(c *gin.Context) {
	company, err := scopedSalesCompany(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	filter, err := billingReportFilterFromQuery(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	filter.CompanyId = company.Id
	filter.UserId = 0
	filter.OwnerUserId = 0
	filter.ChannelId = 0
	filter.Reports = []string{model.BillingReportTypeCompany}
	writeBillingReport(c, filter, "sales.customer.billing_report.export", map[string]interface{}{
		"company_id": company.Id,
	})
}

func writeBillingReport(c *gin.Context, filter model.BillingReportFilter, auditAction string, auditParams map[string]interface{}) {
	select {
	case billingReportExportSlots <- struct{}{}:
		defer func() { <-billingReportExportSlots }()
	default:
		c.Header("Retry-After", "30")
		c.JSON(http.StatusTooManyRequests, gin.H{
			"success": false,
			"message": "Billing report export is busy; try again later",
		})
		return
	}
	report, err := model.GetBillingReport(filter)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	data, err := service.BuildBillingReportExcel(report, filter.Reports)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if auditParams == nil {
		auditParams = map[string]interface{}{}
	}
	auditParams["start_at"] = filter.StartAt
	auditParams["end_at"] = filter.EndAt
	auditParams["users"] = len(report.Users)
	auditParams["companies"] = len(report.Companies)
	auditParams["channels"] = len(report.Channels)
	recordManageAudit(c, auditAction, auditParams)
	startLabel := time.Unix(filter.StartAt, 0).In(time.Local).Format("20060102")
	endLabel := time.Unix(filter.EndAt-1, 0).In(time.Local).Format("20060102")
	filename := fmt.Sprintf("billing-report-%s-%s.xlsx", startLabel, endLabel)
	c.Header("Content-Disposition", "attachment; filename="+filename)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}

func billingReportFilterFromQuery(c *gin.Context) (model.BillingReportFilter, error) {
	startDate := strings.TrimSpace(c.Query("start_date"))
	endDate := strings.TrimSpace(c.Query("end_date"))
	if startDate == "" || endDate == "" {
		return model.BillingReportFilter{}, errors.New("start_date and end_date are required (YYYY-MM-DD)")
	}
	start, err := time.ParseInLocation(billingReportDateFormat, startDate, time.Local)
	if err != nil {
		return model.BillingReportFilter{}, errors.New("invalid start_date, expected YYYY-MM-DD")
	}
	end, err := time.ParseInLocation(billingReportDateFormat, endDate, time.Local)
	if err != nil {
		return model.BillingReportFilter{}, errors.New("invalid end_date, expected YYYY-MM-DD")
	}
	startAt := start.Unix()
	endAt := end.AddDate(0, 0, 1).Unix()
	if endAt <= startAt {
		return model.BillingReportFilter{}, errors.New("end_date must not be before start_date")
	}
	filter := model.BillingReportFilter{StartAt: startAt, EndAt: endAt}
	if filter.UserId, err = businessQueryID(c, "user_id"); err != nil {
		return model.BillingReportFilter{}, err
	}
	if filter.CompanyId, err = businessQueryID(c, "company_id"); err != nil {
		return model.BillingReportFilter{}, err
	}
	if filter.ChannelId, err = businessQueryID(c, "channel_id"); err != nil {
		return model.BillingReportFilter{}, err
	}
	rawReports := strings.TrimSpace(c.Query("report_types"))
	if rawReports == "" {
		rawReports = strings.TrimSpace(c.Query("reports"))
	}
	if rawReports != "" {
		seen := map[string]struct{}{}
		for _, item := range strings.Split(rawReports, ",") {
			reportType := strings.TrimSpace(item)
			if reportType == "" {
				continue
			}
			if reportType != model.BillingReportTypeUser &&
				reportType != model.BillingReportTypeCompany &&
				reportType != model.BillingReportTypeChannel {
				return model.BillingReportFilter{}, errors.New("invalid report_types value")
			}
			if _, ok := seen[reportType]; ok {
				continue
			}
			seen[reportType] = struct{}{}
			filter.Reports = append(filter.Reports, reportType)
		}
	}
	return filter, nil
}
