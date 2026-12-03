package dashboard

import (
	"net/http"
	"net/url"
	"slices"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// ChangeOrganizationPlanFormData offers the plans of selectablePlans. ChangeOrganizationPlanCmd
// requires AcceptChargesByInvoice.
type ChangeOrganizationPlanFormData struct {
	Plan                   plan.Plan `validate:"required" form_allowed_values:"Pro,Unlimited"`
	AcceptChargesByInvoice bool
}

// ChangeOrganizationPlanDialog is the form of ChangeOrganizationPlanCmd.
type ChangeOrganizationPlanDialog struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewChangeOrganizationPlanDialog(infra *common.Infra, actions *Actions) *ChangeOrganizationPlanDialog {
	config := actionx.NewConfig(
		actions.tenantRoute("change-organization-plan-dialog"),
		true,
	).SetUsesSeparatedCmd(true)
	return &ChangeOrganizationPlanDialog{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *ChangeOrganizationPlanDialog) ModalLinkAttrs(tenantID string, tenantPlan plan.Plan) widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxPost: tenantEndpoint(qq.FormEndpoint(), tenantID) + "?" + url.Values{
			"wrapper": {actionx.ResponseWrapperDialog.String()},
		}.Encode(),
		HxVals:        util.JSON(qq.actions.ChangeOrganizationPlanCmd.Data(tenantPlan)),
		LoadInPopover: true,
	}
}

func (qq *ChangeOrganizationPlanDialog) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	return qq.FormHandler(rw, req, ctx)
}

func (qq *ChangeOrganizationPlanDialog) FormHandler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := requireOrganizationPlanChange(qq.infra, ctx); err != nil {
		return err
	}

	data, err := autil.FormDataX[ChangeOrganizationPlanCmdData](rw, req, ctx, true)
	if err != nil {
		return err
	}
	// The current plan only preselects an option. An organization on Trial, or without a plan
	// because it was created before plans existed, chooses a paid plan here.
	selectedPlan, err := plan.PlanString(data.Plan)
	if err != nil {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Invalid plan.")
	}
	if !slices.Contains(selectablePlans, selectedPlan) {
		selectedPlan = plan.Pro
	}

	form := &widget.Form{
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.actions.ChangeOrganizationPlanCmd.TenantEndpoint(ctx.TenantCtx().TenantID),
			HxSwap: "none",
		},
		Children: []widget.IWidget{
			widget.NewFormFields(ctx, &ChangeOrganizationPlanFormData{Plan: selectedPlan}),
		},
	}

	return qq.infra.Renderer().Render(rw, ctx, autil.WrapWidget(
		widget.T("Change plan"),
		widget.T("Save"),
		form,
		actionx.ResponseWrapper(req.URL.Query().Get("wrapper")),
		widget.DialogLayoutDefault,
	))
}
