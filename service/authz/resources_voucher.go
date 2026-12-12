package authz

const (
	ResourceBusinessVoucher = "business_voucher"

	ActionRevoke = "revoke"
)

var (
	BusinessVoucherRead    = Permission{Resource: ResourceBusinessVoucher, Action: ActionRead}
	BusinessVoucherCreate  = Permission{Resource: ResourceBusinessVoucher, Action: ActionCreate}
	BusinessVoucherApprove = Permission{Resource: ResourceBusinessVoucher, Action: ActionApprove}
	BusinessVoucherRevoke  = Permission{Resource: ResourceBusinessVoucher, Action: ActionRevoke}
)

func init() {
	// Rebate vouchers deliberately reuse the existing finance roles: the operator
	// who records an offline rebate is the same role that records an offline
	// payment, and the reviewer is the same independent checker.
	RegisterResource(ResourceDefinition{
		Resource: ResourceBusinessVoucher,
		LabelKey: "Rebate vouchers",
		Actions: []ActionDefinition{
			{Action: ActionRead, LabelKey: "Read rebate vouchers", DescriptionKey: "View voucher grants and customer voucher balances.", DefaultRoles: []string{BusinessRolePlatformManager, BusinessRoleFinanceEntry, BusinessRoleFinanceApprover}},
			{Action: ActionCreate, LabelKey: "Create voucher grants", DescriptionKey: "Record an offline rebate as a pending voucher grant.", DefaultRoles: []string{BusinessRoleFinanceEntry}},
			{Action: ActionApprove, LabelKey: "Approve voucher grants", DescriptionKey: "Approve or reject voucher grants and revoke unused vouchers.", DefaultRoles: []string{BusinessRoleFinanceApprover}},
			{Action: ActionRevoke, LabelKey: "Revoke unused vouchers", DescriptionKey: "Void an unused voucher batch before it expires.", DefaultRoles: []string{BusinessRoleFinanceApprover}},
		},
	})
}
