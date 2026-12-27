package dashboard

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	tenantmodel "github.com/simpledms/simpledms/model/main/tenant"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type RenameOrganizationCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[RenameOrganizationCmdData]
}

func NewRenameOrganizationCmd(infra *common.Infra, actions *Actions) *RenameOrganizationCmd {
	config := actionx.NewConfig(actions.Route("rename-organization-cmd"), false)
	return &RenameOrganizationCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
		FormHelper: autil.NewFormHelperX[RenameOrganizationCmdData](
			infra,
			config,
			widget.T("Rename organization"),
			widget.T("Rename"),
		),
	}
}

func (qq *RenameOrganizationCmd) Data(name string) *RenameOrganizationCmdData {
	return &RenameOrganizationCmdData{Name: name}
}

func (qq *RenameOrganizationCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	data, err := autil.FormData[RenameOrganizationCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	tenantm := tenantmodel.NewTenant(ctx.TenantCtx().Tenant)
	if err := tenantm.Rename(ctx, data.Name); err != nil {
		return err
	}

	rw.Header().Set("HX-Trigger", event.OrganizationUpdated.String())
	rw.AddRenderables(widget.NewSnackbarf("Organization renamed to «%s».", tenantm.Name()))
	return nil
}
