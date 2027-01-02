package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
)

// registerBusinessRoutes keeps commercial workflows separate from legacy
// AdminAuth routes. Business-role users are ordinary system users and gain only
// these explicitly permission-gated endpoints.
func registerBusinessRoutes(apiRouter *gin.RouterGroup) {
	apiRouter.GET("/business/status", controller.GetBusinessPublicStatus)

	businessRoute := apiRouter.Group("/business")
	businessRoute.Use(middleware.UserAuth())
	{
		selfRoute := businessRoute.Group("/self")
		{
			selfRoute.GET("/ledger", controller.ListMyBalanceLedgers)
			selfRoute.GET("/ledger/export", controller.ExportMyBalanceLedgers)
			selfRoute.GET("/consumption", controller.ListMyBusinessConsumptions)
			selfRoute.GET("/consumption/export", controller.ExportMyBusinessConsumptions)
			selfRoute.GET("/billing-report/export", controller.ExportMyBillingReport)
			// P0-04 用户控制台汇总（余额/冻结/错误率/待办）。
			selfRoute.GET("/dashboard", controller.GetUserDashboardSummary)
			selfRoute.GET("/vouchers", controller.ListMyVouchers)
			selfRoute.GET("/vouchers/summary", controller.GetMyVoucherSummary)
		}

		// P0-02 企业自助开户与资料维护（无需业务角色，仅限本人企业）。
		businessRoute.POST("/companies/self", controller.CreateSelfCompany)
		businessRoute.PUT("/companies/self/:id", controller.UpdateSelfCompany)
		businessRoute.GET("/self/company", controller.GetMyCompany)
		// 企业 owner 自助把 Key 建到自己项目下：先列出可归属的项目。
		businessRoute.GET("/self/projects", controller.ListMyBusinessProjects)

		// 平台管理账户在建客户时与建好后都可勾选账号，这里提供统一的候选人搜索。
		businessRoute.GET("/companies/user-candidates", middleware.RequirePermission(authz.BusinessCompanyRead), controller.ListCompanyUserCandidates)

		businessRoute.GET("/role-assignments/:user_id", middleware.RootAuth(), controller.GetUserBusinessRoles)
		businessRoute.PUT("/role-assignments/:user_id", middleware.RootAuth(), controller.SetUserBusinessRoles)
		businessRoute.GET("/sales/accounts", middleware.RootAuth(), controller.ListSalesAccounts)
		businessRoute.POST("/sales/accounts", middleware.RootAuth(), controller.CreateSalesAccount)
		businessRoute.POST("/sales/accounts/promote", middleware.RootAuth(), controller.PromoteUserToSalesAccount)
		businessRoute.GET("/sales/accounts/:id", middleware.RootAuth(), controller.GetSalesAccountProfile)
		businessRoute.PUT("/sales/accounts/:id", middleware.RootAuth(), controller.SaveSalesAccountProfile)
		businessRoute.PUT("/sales/accounts/:id/status", middleware.RootAuth(), controller.SetSalesAccountStatus)
		businessRoute.GET("/sales/accounts/:id/customers", middleware.RootAuth(), controller.ListSalesAccountCustomers)

		companyRoute := businessRoute.Group("/companies")
		{
			companyRoute.GET("", middleware.RequirePermission(authz.BusinessCompanyRead), controller.ListCompanies)
			companyRoute.POST("", middleware.RequirePermission(authz.BusinessCompanyCreate), controller.CreateCompany)
			companyRoute.PUT("/:id", middleware.RequirePermission(authz.BusinessCompanyUpdate), controller.UpdateCompany)
			companyRoute.GET("/:id/projects", middleware.RequirePermission(authz.BusinessProjectRead), controller.ListCompanyProjects)
			companyRoute.GET("/:id/members", middleware.RequirePermission(authz.BusinessCompanyRead), controller.ListCompanyMembers)
			companyRoute.PUT("/:id/members", middleware.RequirePermission(authz.BusinessCompanyUpdate), controller.UpdateCompanyMembers)
			companyRoute.DELETE("/:id", middleware.RequirePermission(authz.BusinessCompanyUpdate), controller.DeleteBusinessCompany)
			companyRoute.POST("/:id/assignments", middleware.RequirePermission(authz.BusinessCustomerAssignmentUpdate), controller.AssignCustomer)
			companyRoute.POST("/assignments/batch", middleware.RequirePermission(authz.BusinessCustomerAssignmentUpdate), controller.AssignCustomers)
		}

		projectRoute := businessRoute.Group("/projects")
		{
			projectRoute.POST("", middleware.RequirePermission(authz.BusinessProjectCreate), controller.CreateBusinessProject)
			projectRoute.GET("/:id", middleware.RequirePermission(authz.BusinessProjectRead), controller.GetBusinessProject)
			projectRoute.PUT("/:id", middleware.RequirePermission(authz.BusinessProjectUpdate), controller.UpdateBusinessProject)
			projectRoute.DELETE("/:id", middleware.RequirePermission(authz.BusinessProjectUpdate), controller.DeleteBusinessProject)
			projectRoute.GET("/:id/summary", middleware.RequirePermission(authz.BusinessProjectRead), controller.GetBusinessProjectSummary)
			projectRoute.GET("/:id/tokens", middleware.RequirePermission(authz.BusinessProjectRead), controller.ListBusinessProjectTokens)
			projectRoute.POST("/:id/tokens", middleware.RequirePermission(authz.BusinessProjectUpdate), controller.CreateBusinessProjectToken)
			projectRoute.GET("/:id/token-candidates", middleware.RequirePermission(authz.BusinessProjectRead), controller.ListBusinessProjectTokenCandidates)
			projectRoute.POST("/:id/tokens/:token_id", middleware.RequirePermission(authz.BusinessProjectUpdate), controller.AssignBusinessProjectToken)
			projectRoute.DELETE("/:id/tokens/:token_id", middleware.RequirePermission(authz.BusinessProjectUpdate), controller.UnbindBusinessProjectToken)
		}

		financeRoute := businessRoute.Group("/finance")
		{
			financeRoute.GET("/manual-credits", middleware.RequirePermission(authz.BusinessManualCreditRead), controller.ListManualCreditRequests)
			financeRoute.POST("/manual-credits", middleware.RequirePermission(authz.BusinessManualCreditCreate), controller.CreateManualCreditRequest)
			financeRoute.POST("/manual-credits/:id/approve", middleware.RequirePermission(authz.BusinessManualCreditApprove), controller.ApproveManualCreditRequest)
			financeRoute.POST("/manual-credits/:id/approve-escalation", middleware.RootAuth(), controller.ApproveEscalatedManualCreditRequest)
			financeRoute.POST("/manual-credits/:id/reject", middleware.RequirePermission(authz.BusinessManualCreditApprove), controller.RejectManualCreditRequest)
			financeRoute.GET("/budget-reconciliations", middleware.RequirePermission(authz.BusinessManualCreditRead), controller.ListBusinessProjectBudgetReconciliations)
			financeRoute.POST("/budget-reconciliations/:id/resolve", middleware.RequirePermission(authz.BusinessFinanceReconcile), controller.ReconcileBusinessProjectBudgetReservation)
			financeRoute.GET("/ledger", middleware.RequirePermission(authz.BusinessLedgerRead), controller.ListBalanceLedgers)
			financeRoute.GET("/consumption", middleware.RequirePermission(authz.BusinessLedgerRead), controller.ListBusinessConsumptions)
			financeRoute.GET("/ledger/export", middleware.RequirePermission(authz.BusinessLedgerRead), controller.ExportBalanceLedgers)
			financeRoute.GET("/consumption/export", middleware.RequirePermission(authz.BusinessLedgerRead), controller.ExportBusinessConsumptions)
			financeRoute.GET("/billing-report/export", middleware.RequirePermission(authz.BusinessLedgerRead), controller.ExportFinanceBillingReport)
			financeRoute.POST("/ledger/:id/reverse", middleware.RequirePermission(authz.BusinessManualCreditCreate), controller.ReverseBalanceLedger)
			financeRoute.POST("/companies/:company_id/opening-balance", middleware.RootAuth(), controller.InitializeBusinessOpeningBalance)

			// 返点优惠券：财务录入手工返点，独立审批后生成券实例。
			financeRoute.GET("/voucher-grants", middleware.RequirePermission(authz.BusinessVoucherRead), controller.ListVoucherGrants)
			financeRoute.POST("/voucher-grants", middleware.RequirePermission(authz.BusinessVoucherCreate), controller.CreateVoucherGrant)
			financeRoute.POST("/voucher-grants/:id/approve", middleware.RequirePermission(authz.BusinessVoucherApprove), controller.ApproveVoucherGrant)
			financeRoute.POST("/voucher-grants/:id/reject", middleware.RequirePermission(authz.BusinessVoucherApprove), controller.RejectVoucherGrant)
			financeRoute.GET("/vouchers", middleware.RequirePermission(authz.BusinessVoucherRead), controller.ListUserVouchers)
			financeRoute.POST("/vouchers/:id/revoke", middleware.RequirePermission(authz.BusinessVoucherRevoke), controller.RevokeUserVoucher)

			// 月度对账单：按企业生成、确认与导出。
			financeRoute.GET("/statements", middleware.RequirePermission(authz.BusinessVoucherRead), controller.ListBillingStatements)
			financeRoute.POST("/statements/generate", middleware.RequirePermission(authz.BusinessVoucherCreate), controller.GenerateBillingStatementHandler)
			financeRoute.POST("/statements/:id/confirm", middleware.RequirePermission(authz.BusinessVoucherApprove), controller.ConfirmBillingStatement)
			financeRoute.GET("/statements/export", middleware.RequirePermission(authz.BusinessVoucherRead), controller.ExportBillingStatements)
		}

		assignmentRoute := businessRoute.Group("/customer-assignments")
		{
			assignmentRoute.GET("", middleware.RequirePermission(authz.BusinessCustomerAssignmentRead), controller.ListCustomerAssignments)
		}

		salesRoute := businessRoute.Group("/sales")
		salesRoute.Use(middleware.RequirePermission(authz.BusinessSalesRead))
		{
			salesRoute.GET("/customers", controller.ListSalesCustomers)
			salesRoute.GET("/customers/:id/summary", controller.GetSalesCustomerSummary)
			salesRoute.GET("/customers/:id/profile", controller.GetSalesCustomerProfile)
			salesRoute.PUT("/customers/:id/profile", controller.UpdateSalesCustomerProfile)
			// Member roster of an assigned customer. Scope comes from the active
			// assignment, matching the profile endpoints: a sales user has no
			// platform-wide company permission but must be able to staff the
			// customers handed to them.
			salesRoute.GET("/customers/:id/members", controller.GetSalesCustomerMembers)
			salesRoute.PUT("/customers/:id/members", controller.UpdateSalesCustomerMembers)
			salesRoute.GET("/customers/:id/logs", controller.GetSalesCustomerLogs)
			salesRoute.GET("/customers/:id/export-model-options", controller.GetSalesCustomerExportModelOptions)
			salesRoute.GET("/customers/:id/ledger/export", controller.ExportSalesCustomerLedger)
			salesRoute.GET("/customers/:id/consumption/export", controller.ExportSalesCustomerConsumption)
			salesRoute.GET("/customers/:id/billing-report/export", controller.ExportSalesCustomerBillingReport)
			salesRoute.GET("/customers/:id/projects", controller.GetSalesCustomerProjects)
			salesRoute.GET("/customers/:id/credits", controller.GetSalesCustomerCredits)
			salesRoute.GET("/customers/:id/ledger", controller.GetSalesCustomerLedger)
			salesRoute.POST("/customers/:id/credits", controller.CreateSalesCustomerCreditRequest)
			salesRoute.GET("/customers/:id/member-consumption", controller.GetSalesCustomerMemberConsumption)
			salesRoute.GET("/customers/:id/follow-ups", middleware.RequirePermission(authz.BusinessFollowUpRead), controller.ListSalesCustomerFollowUps)
			salesRoute.POST("/customers/:id/follow-ups", middleware.RequirePermission(authz.BusinessFollowUpCreate), controller.CreateSalesCustomerFollowUp)
			salesRoute.PUT("/follow-ups/:id", middleware.RequirePermission(authz.BusinessFollowUpUpdate), controller.UpdateSalesCustomerFollowUp)
			salesRoute.GET("/reminders", middleware.RequirePermission(authz.BusinessFollowUpRead), controller.ListSalesCustomerReminders)
		}

		operationsRoute := businessRoute.Group("/operations")
		{
			operationsRoute.GET("/overview", middleware.RequirePermission(authz.BusinessReportRead), controller.GetBusinessOperationsOverview)
			operationsRoute.GET("/users", middleware.RequirePermission(authz.BusinessOperationsRead), controller.ListPlatformReadOnlyUsers)
			operationsRoute.GET("/ledger", middleware.RequirePermission(authz.BusinessOperationsRead), controller.ListPlatformReadOnlyLedger)
			operationsRoute.GET("/consumption", middleware.RequirePermission(authz.BusinessOperationsRead), controller.ListPlatformReadOnlyConsumptions)
			operationsRoute.GET("/adjustments", middleware.RequirePermission(authz.BusinessOperationsRead), controller.ListPlatformReadOnlyAdjustments)
			operationsRoute.GET("/finance", middleware.RequirePermission(authz.BusinessOperationsRead), controller.GetPlatformReadOnlyFinanceOverview)
			operationsRoute.GET("/audit", middleware.RequirePermission(authz.BusinessOperationsRead), controller.ListBusinessAuditEvents)
			operationsRoute.GET("/channel-health", middleware.RequirePermission(authz.BusinessOperationsRead), controller.ListBusinessChannelHealth)
			operationsRoute.GET("/announcements", middleware.RequirePermission(authz.BusinessOperationsRead), controller.ListBusinessAnnouncements)
			operationsRoute.POST("/announcements", middleware.RequirePermission(authz.BusinessOperationsUpdate), controller.SaveBusinessAnnouncement)
			operationsRoute.PUT("/announcements", middleware.RequirePermission(authz.BusinessOperationsUpdate), controller.SaveBusinessAnnouncement)
		}
	}
}
