package dashboard

import (
	"log"
	"net/http"
	"slices"
	"time"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/privacy"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/mailer"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// selectablePlans are the plans an owner can switch to, see ADR owners_switch_plans. Both are
// charged by invoice, which the owner must accept. There is no way back to Trial.
var selectablePlans = []plan.Plan{plan.Pro, plan.Unlimited}

// ChangeOrganizationPlanCmd lets an owner switch the plan of the organization in its path and
// notifies the owner and the system administrator by email. Switching requires accepting that
// the plan is charged by invoice and records when.
type ChangeOrganizationPlanCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewChangeOrganizationPlanCmd(infra *common.Infra, actions *Actions) *ChangeOrganizationPlanCmd {
	config := actionx.NewConfig(actions.tenantRoute("change-organization-plan-cmd"), false)
	return &ChangeOrganizationPlanCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *ChangeOrganizationPlanCmd) Data(tenantPlan plan.Plan) *ChangeOrganizationPlanCmdData {
	return &ChangeOrganizationPlanCmdData{Plan: tenantPlan.String()}
}

func (qq *ChangeOrganizationPlanCmd) TenantEndpoint(tenantID string) string {
	return tenantEndpoint(qq.Endpoint(), tenantID)
}

func (qq *ChangeOrganizationPlanCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := requireOrganizationPlanChange(qq.infra, ctx); err != nil {
		return err
	}

	data, err := autil.FormData[ChangeOrganizationPlanCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	targetPlan, err := plan.PlanString(data.Plan)
	if err != nil || !slices.Contains(selectablePlans, targetPlan) {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Invalid plan.")
	}

	tenantx := ctx.TenantCtx().Tenant
	previousPlan := tenantx.Plan
	if previousPlan == targetPlan {
		return e.NewHTTPErrorf(http.StatusBadRequest, "The organization already has this plan.")
	}

	mainCtx := ctx.MainCtx()
	if !data.AcceptChargesByInvoice {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Please accept that paid plans are charged by invoice.")
	}
	update := mainCtx.MainTx.Tenant.UpdateOneID(tenantx.ID).
		SetPlan(targetPlan).
		SetInvoiceChargesAcceptedAt(time.Now())
	if err := autil.ApplyBillingDetails(rw, req, ctx, update); err != nil {
		return err
	}
	if err := update.Exec(ctx); err != nil {
		log.Println(err)
		return err
	}

	// Both mails are queued in the transaction of the change, so none is sent without it.
	owner := mainCtx.Account
	mailx := mailer.NewTenantMailer(tenantx.ID)
	mailx.OrganizationPlanChanged(
		ctx, owner, tenantx.Name, previousPlan, targetPlan, owner.Email.String(),
	)
	admin, err := firstSystemAdmin(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	if admin != nil && admin.ID != owner.ID {
		mailx.OrganizationPlanChanged(
			ctx, admin, tenantx.Name, previousPlan, targetPlan, owner.Email.String(),
		)
	}

	rw.Header().Set("HX-Trigger", event.OrganizationPlanChanged.String())
	planName := widget.T(targetPlan.FormLabel()).String(ctx)
	rw.AddRenderables(widget.NewSnackbarf("Plan changed to %s.", planName))
	return nil
}

// requireOrganizationPlanChange allows owners to change the plan in SaaS mode, where the
// plan sets the storage quota.
func requireOrganizationPlanChange(infra *common.Infra, ctx ctxx.Context) error {
	if !infra.SystemConfig().IsSaaSModeEnabled() {
		return e.NewHTTPErrorf(http.StatusNotFound, "The requested page was not found.")
	}
	return autil.RequireTenantOwner(ctx)
}

// firstSystemAdmin returns the platform administrator that also receives registration mails,
// see SignUpCmd, or nil if there is none.
func firstSystemAdmin(ctx ctxx.Context) (*entmain.Account, error) {
	admin, err := ctx.MainCtx().MainTx.Account.Query().
		Where(account.RoleEQ(mainrole.Admin), account.DeletedAtIsNil()).
		Order(account.ByCreatedAt(), account.ByID(sql.OrderAsc())).
		First(privacy.DecisionContext(ctx, privacy.Allow))
	if entmain.IsNotFound(err) {
		return nil, nil
	}
	return admin, err
}
