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

type SetPermanentDeletionCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewSetPermanentDeletionCmd(infra *common.Infra, actions *Actions) *SetPermanentDeletionCmd {
	config := actionx.NewConfig(actions.Route("set-permanent-deletion-cmd"), false)
	return &SetPermanentDeletionCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *SetPermanentDeletionCmd) Data(isAllowed bool) *SetPermanentDeletionCmdData {
	return &SetPermanentDeletionCmdData{IsAllowed: isAllowed}
}

func (qq *SetPermanentDeletionCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	data, err := autil.FormData[SetPermanentDeletionCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	err = tenantmodel.NewTenant(ctx.TenantCtx().Tenant).
		SetPermanentDeletionAllowed(ctx, data.IsAllowed)
	if err != nil {
		return err
	}

	rw.Header().Set("HX-Trigger", event.OrganizationUpdated.String())
	if data.IsAllowed {
		rw.AddRenderables(widget.NewSnackbarf("Files can now be deleted permanently."))
	} else {
		rw.AddRenderables(widget.NewSnackbarf("Files can no longer be deleted permanently."))
	}
	return nil
}
