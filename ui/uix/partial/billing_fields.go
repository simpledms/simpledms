package partial

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	tenantmodel "github.com/simpledms/simpledms/model/main/tenant"
)

// BillingFields is shared by the owner and administrator plan dialogs.
type BillingFields struct {
	widget.Widget[BillingFields]
	Heading   *widget.Heading
	Address   *widget.FormFields
	VATNumber *widget.TextField
}

func NewBillingFields(ctx ctxx.Context, organization *entmain.Tenant) *BillingFields {
	return &BillingFields{
		Heading: widget.H(widget.HeadingTypeTitleMd, widget.T("Billing address")),
		Address: widget.NewFormFields(ctx, tenantmodel.NewBillingAddressData(organization)),
		VATNumber: &widget.TextField{
			Name:           "VATNumber",
			Type:           "text",
			Label:          widget.T("VAT number"),
			DefaultValue:   organization.VatID,
			SupportingText: widget.T("Required for companies in the EU or EEA."),
		},
	}
}

func (qq *BillingFields) TemplateName() string {
	return "BillingFields"
}

func (qq *BillingFields) Name() string {
	return qq.TemplateName()
}
