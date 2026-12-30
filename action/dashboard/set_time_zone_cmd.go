package dashboard

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/timezone"
	tenantmodel "github.com/simpledms/simpledms/model/main/tenant"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type SetTimeZoneCmd struct {
	infra *common.Infra
	*actionx.Config
}

func NewSetTimeZoneCmd(infra *common.Infra, actions *Actions) *SetTimeZoneCmd {
	return &SetTimeZoneCmd{
		infra:  infra,
		Config: actionx.NewConfig(actions.Route("set-time-zone-cmd"), false),
	}
}

func (qq *SetTimeZoneCmd) FormHandler(
	rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context,
) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	field := &widget.SelectField{
		Widget:       widget.Widget[widget.SelectField]{ID: "organizationTimeZone"},
		Name:         "TimeZone",
		Label:        widget.T("Time zone"),
		DefaultValue: ctx.Location().String(),
		IsRequired:   true,
	}
	for _, name := range timezone.Names() {
		field.Options = append(field.Options, &widget.SelectOption{Value: name, Label: widget.Tu(name)})
	}
	form := &widget.Form{
		HTMXAttrs: widget.HTMXAttrs{HxPost: qq.Endpoint(), HxSwap: "none"},
		Children:  []widget.IWidget{field},
	}
	return qq.infra.Renderer().Render(rw, ctx, autil.WrapWidget(
		widget.T("Change time zone"), widget.T("Save"), form,
		actionx.ResponseWrapperDialog, widget.DialogLayoutDefault,
	))
}

func (qq *SetTimeZoneCmd) Handler(
	rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context,
) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	data, err := autil.FormData[SetTimeZoneCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	if err := tenantmodel.NewTenant(ctx.TenantCtx().Tenant).SetTimeZone(ctx, data.TimeZone); err != nil {
		return err
	}
	rw.Header().Set("HX-Trigger", event.OrganizationUpdated.String())
	rw.AddRenderables(widget.NewSnackbarf("Time zone changed."))
	return nil
}
