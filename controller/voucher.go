package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// 返点优惠券（voucher）
//
// 财务线下算出返点后，通过这里录入一张「发券单」；另一名审批人通过后才生成
// 券实例。券金额永远不进入 User.Quota，所以返点资金不会被误认为充值现金。
// ---------------------------------------------------------------------------

func ListVoucherGrants(c *gin.Context) {
	filter := model.VoucherGrantFilter{
		Status:  strings.TrimSpace(c.Query("status")),
		Keyword: strings.TrimSpace(c.Query("keyword")),
	}
	for _, key := range []string{"company_id", "user_id"} {
		id, err := businessQueryID(c, key)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if key == "company_id" {
			filter.CompanyId = id
		} else {
			filter.UserId = id
		}
	}
	pageInfo := common.GetPageQuery(c)
	grants, total, err := model.ListVoucherGrants(filter, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	businessPageSuccess(c, grants, total)
}

func CreateVoucherGrant(c *gin.Context) {
	var request model.VoucherGrant
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	request.CreatedBy = c.GetInt("id")
	if err := model.CreateVoucherGrant(&request, businessAuditActor(c)); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, request.BeneficiaryUserId, "finance.voucher_grant.create", map[string]interface{}{
		"grant_id":           request.Id,
		"company_id":         request.CompanyId,
		"import_amount":      request.InputAmount.String(),
		"currency":           request.Currency,
		"amount_quota":       request.AmountQuota,
		"expires_at":         request.ExpiresAt,
		"external_reference": request.ExternalReference,
	})
	common.ApiSuccess(c, request)
}

func ApproveVoucherGrant(c *gin.Context) {
	id, err := businessPathID(c, "id")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	voucher, err := model.ApproveVoucherGrant(id, businessAuditActor(c))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "finance.voucher_grant.approve", map[string]interface{}{
		"grant_id":     id,
		"user_voucher": voucher.Id,
		"amount_quota": voucher.AmountQuota,
		"expires_at":   voucher.ExpiresAt,
		"beneficiary":  voucher.UserId,
	})
	common.ApiSuccess(c, voucher)
}

func RejectVoucherGrant(c *gin.Context) {
	id, err := businessPathID(c, "id")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var input struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		common.ApiError(c, err)
		return
	}
	grant, err := model.RejectVoucherGrant(id, input.Reason, businessAuditActor(c))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "finance.voucher_grant.reject", map[string]interface{}{"grant_id": id, "reason": input.Reason})
	common.ApiSuccess(c, grant)
}

func ListUserVouchers(c *gin.Context) {
	filter := model.VoucherFilter{Status: strings.TrimSpace(c.Query("status"))}
	for _, key := range []string{"company_id", "user_id"} {
		id, err := businessQueryID(c, key)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if key == "company_id" {
			filter.CompanyId = id
		} else {
			filter.UserId = id
		}
	}
	pageInfo := common.GetPageQuery(c)
	vouchers, total, err := model.ListUserVouchers(filter, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	businessPageSuccess(c, vouchers, total)
}

func RevokeUserVoucher(c *gin.Context) {
	id, err := businessPathID(c, "id")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var input struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		common.ApiError(c, err)
		return
	}
	voucher, err := model.RevokeUserVoucher(id, input.Reason, businessAuditActor(c))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, voucher.UserId, "finance.voucher.revoke", map[string]interface{}{
		"user_voucher_id": id,
		"reason":          input.Reason,
		"remaining_quota": voucher.RemainingQuota,
	})
	common.ApiSuccess(c, voucher)
}

// GetMyVoucherSummary is the customer-facing voucher position (self-service).
func GetMyVoucherSummary(c *gin.Context) {
	userId := c.GetInt("id")
	summary, err := model.GetUserVoucherSummary(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, summary)
}

func ListMyVouchers(c *gin.Context) {
	userId := c.GetInt("id")
	filter := model.VoucherFilter{
		Status: strings.TrimSpace(c.Query("status")),
		UserId: userId,
	}
	pageInfo := common.GetPageQuery(c)
	vouchers, total, err := model.ListUserVouchers(filter, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	businessPageSuccess(c, vouchers, total)
}

// ---------------------------------------------------------------------------
// 月度对账单（billing statement）
// ---------------------------------------------------------------------------

func ListBillingStatements(c *gin.Context) {
	filter := model.BillingStatementFilter{
		Period: strings.TrimSpace(c.Query("period")),
		Status: strings.TrimSpace(c.Query("status")),
	}
	companyId, err := businessQueryID(c, "company_id")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	filter.CompanyId = companyId
	pageInfo := common.GetPageQuery(c)
	statements, total, err := model.ListBillingStatements(filter, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	businessPageSuccess(c, statements, total)
}

// GenerateBillingStatementHandler (re)builds one company-period statement on
// demand so finance can preview before the monthly task runs.
func GenerateBillingStatementHandler(c *gin.Context) {
	var input struct {
		CompanyId int    `json:"company_id"`
		Period    string `json:"period"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		common.ApiError(c, err)
		return
	}
	statement, err := model.GenerateBillingStatement(input.CompanyId, input.Period)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "finance.statement.generate", map[string]interface{}{
		"company_id": input.CompanyId,
		"period":     input.Period,
		"paid_quota": statement.PaidQuota,
	})
	common.ApiSuccess(c, statement)
}

func ConfirmBillingStatement(c *gin.Context) {
	id, err := businessPathID(c, "id")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	statement, err := model.ConfirmBillingStatement(id, businessAuditActor(c))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "finance.statement.confirm", map[string]interface{}{
		"statement_id": id,
		"period":       statement.Period,
		"company_id":   statement.CompanyId,
	})
	common.ApiSuccess(c, statement)
}

func ExportBillingStatements(c *gin.Context) {
	filter := model.BillingStatementFilter{
		Period: strings.TrimSpace(c.Query("period")),
		Status: strings.TrimSpace(c.Query("status")),
	}
	companyId, err := businessQueryID(c, "company_id")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	filter.CompanyId = companyId
	statements, err := model.ListBillingStatementsForExport(filter, 10000)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// Finance delivers these rows to customers, so the enterprise name travels
	// with the id; a bare numeric id is not a deliverable statement.
	companyIds := make([]int, 0, len(statements))
	for _, statement := range statements {
		companyIds = append(companyIds, statement.CompanyId)
	}
	companyNames, nameErr := model.CompanyNamesByIds(companyIds)
	if nameErr != nil {
		common.SysError("failed to resolve company names for statement export: " + nameErr.Error())
		companyNames = map[int]string{}
	}
	recordManageAudit(c, "finance.statement.export", map[string]interface{}{
		"period":     filter.Period,
		"company_id": filter.CompanyId,
		"total_rows": len(statements),
	})
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="billing-statements-`+safeCSVFilenamePart(filter.Period)+`.csv"`)
	c.Status(http.StatusOK)
	// BOM keeps Excel from mis-decoding the Chinese header.
	_, _ = c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})
	_, _ = c.Writer.WriteString("period,company_id,company_name,total_usage_quota,voucher_quota,paid_quota,expired_voucher_quota,cost_quota,gross_margin_quota,discrepancy_quota,status,confirmed_at\n")
	for _, statement := range statements {
		_, _ = c.Writer.WriteString(strings.Join([]string{
			csvSafeValue(statement.Period),
			strconv.Itoa(statement.CompanyId),
			csvSafeValue(companyNames[statement.CompanyId]),
			strconv.FormatInt(statement.TotalUsageQuota, 10),
			strconv.FormatInt(statement.VoucherQuota, 10),
			strconv.FormatInt(statement.PaidQuota, 10),
			strconv.FormatInt(statement.ExpiredVoucherQuota, 10),
			strconv.FormatInt(statement.CostQuota, 10),
			strconv.FormatInt(statement.GrossMarginQuota, 10),
			strconv.FormatInt(statement.DiscrepancyQuota, 10),
			csvSafeValue(statement.Status),
			strconv.FormatInt(statement.ConfirmedAt, 10),
		}, ",") + "\n")
	}
}

func safeCSVFilenamePart(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "all"
	}
	var builder strings.Builder
	for _, r := range value {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '-' || r == '_' {
			builder.WriteRune(r)
		}
	}
	if builder.Len() == 0 {
		return "all"
	}
	return builder.String()
}
