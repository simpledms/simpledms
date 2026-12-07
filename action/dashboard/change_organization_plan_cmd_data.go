package dashboard

type ChangeOrganizationPlanCmdData struct {
	Plan                   string `validate:"required"`
	AcceptChargesByInvoice bool
}
