package dashboard

import (
	"log"
	"net/http"

	acommon "github.com/simpledms/simpledms/action/common"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/ui/renderable"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type SystemSettingsPage struct {
	acommon.Page
	infra   *common.Infra
	actions *Actions
}

func NewSystemSettingsPage(infra *common.Infra, actions *Actions) *SystemSettingsPage {
	return &SystemSettingsPage{
		infra:   infra,
		actions: actions,
	}
}

func (qq *SystemSettingsPage) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if ctx.MainCtx().Account.Role != mainrole.Admin {
		return e.NewHTTPErrorf(http.StatusForbidden, "You must be an admin to access system settings.")
	}

	widget, err := qq.Widget(ctx)
	if err != nil {
		return err
	}

	return qq.Render(rw, req, ctx, qq.infra, "System settings", widget)
}

func (qq *SystemSettingsPage) Widget(ctx ctxx.Context) (renderable.Renderable, error) {
	fabs := []*widget.FloatingActionButton{}
	systemCardsWidget, err := qq.actions.SystemCardsPartial.Widget(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	return &widget.MainLayout{
		Navigation: partial2.NewNavigationRail(ctx.MainCtx(), qq.infra, "system-settings", fabs),
		Content: &widget.DefaultLayout{
			AppBar:        qq.appBar(ctx),
			Content:       systemCardsWidget,
			WithPoweredBy: false,
		},
	}, nil
}

func (qq *SystemSettingsPage) appBar(ctx ctxx.Context) *widget.AppBar {
	return &widget.AppBar{
		Leading: &widget.Icon{
			Name: "settings",
		},
		LeadingAltMobile: partial2.NewNavigationRailToggle(),
		Title: &widget.AppBarTitle{
			Text: widget.T("System settings"),
		},
	}
}
