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
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	"github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/fileutil"
	"github.com/simpledms/simpledms/util/httpx"
)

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

	quota := filesystem.NewStorageQuota(true)
	facts := []widget.IWidget{
		widget.Tf(
			"Pro includes %s of storage per user, Unlimited %s for the whole organization.",
			fileutil.FormatSize(quota.LimitBytesForPlan(plan.Pro, 1)),
			fileutil.FormatSize(quota.LimitBytesForPlan(plan.Unlimited, 1)),
		).SetWrap(),
	}
	if ctx.TenantCtx().Tenant.Plan == plan.Trial {
		facts = append(facts, widget.T("You cannot switch back to the Trial afterwards.").SetWrap())
	}

	form := &widget.Form{
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.actions.ChangeOrganizationPlanCmd.TenantEndpoint(ctx.TenantCtx().TenantID),
			HxSwap: "none",
		},
		Children: append(
			facts,
			widget.NewFormFields(ctx, &ChangeOrganizationPlanFormData{Plan: selectedPlan}),
			partial.NewBillingFields(ctx, ctx.TenantCtx().Tenant),
			&widget.Checkbox{
				Name:       "AcceptChargesByInvoice",
				Label:      widget.T("Accept charges by invoice"),
				IsRequired: true,
			},
		),
	}

	return qq.infra.Renderer().Render(rw, ctx, autil.WrapWidget(
		widget.T("Change plan"),
		widget.T("Change plan"),
		form,
		actionx.ResponseWrapper(req.URL.Query().Get("wrapper")),
		widget.DialogLayoutDefault,
	))
}
