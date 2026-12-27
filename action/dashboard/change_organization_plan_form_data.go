package dashboard

import (
	"github.com/simpledms/simpledms/model/main/common/plan"
)

// ChangeOrganizationPlanFormData offers the plans of selectablePlans. ChangeOrganizationPlanCmd
// requires AcceptChargesByInvoice.
type ChangeOrganizationPlanFormData struct {
	Plan                   plan.Plan `validate:"required" form_allowed_values:"Pro,Unlimited"`
	AcceptChargesByInvoice bool      `validate:"required"`
}
