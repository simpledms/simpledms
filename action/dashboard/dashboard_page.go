package dashboard

import (
	"log"
	"net/http"

	"github.com/simpledms/simpledms/action/auth"
	acommon "github.com/simpledms/simpledms/action/common"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/tenantaccess"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/httpx"
)

type DashboardPage struct {
	acommon.Page
	infra   *common.Infra
	actions *Actions
}

func NewDashboardPage(infra *common.Infra, actions *Actions) *DashboardPage {
	return &DashboardPage{
		infra:   infra,
		actions: actions,
	}
}

// Handler leads to the default organization's page, which is the dashboard of accounts in an
// organization. Accounts without an initialized organization, and accounts that must set up
// a passkey first, see DashboardCardsPartial here.
func (qq *DashboardPage) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	isEnrollmentRequired, err := account.NewAccount(ctx.MainCtx().Account).IsTenantPasskeyEnrollmentRequired(ctx)
	if err != nil {
		return err
	}
	if !isEnrollmentRequired {
		tenantx, ok, err := tenantaccess.NewTenantAccessService().DefaultInitializedTenant(
			ctx, ctx.MainCtx().MainTx, ctx.MainCtx().Account.ID,
		)
		if err != nil {
			log.Println(err)
			return err
		}
		if ok {
			organizationPage := auth.PassOnSSONotice(req, route2.SpacesRoot(tenantx.PublicID.String()))
			if req.Header.Get("HX-Request") != "" {
				rw.Header().Set("HX-Redirect", organizationPage)
				return nil
			}
			http.Redirect(rw, req.Request, organizationPage, http.StatusSeeOther)
			return nil
		}
	}

	widget, err := qq.Widget(ctx)
	if err != nil {
		return err
	}
	auth.AddSSONotice(rw, req)

	return qq.Render(rw, req, ctx, qq.infra, "Dashboard", widget)
}

func (qq *DashboardPage) Widget(ctx ctxx.Context) (renderable.Renderable, error) {
	fabs := []*widget.FloatingActionButton{}
	dashboardCardsWidget, err := qq.actions.DashboardCardsPartial.Widget(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	dashboardCardsContent := &widget.Container{
		HTMXAttrs: widget.HTMXAttrs{
			HxGet:     "/",
			HxTrigger: event.HxTrigger(event.AccountDeleted),
			HxTarget:  "#content",
		},
		Child: dashboardCardsWidget,
	}

	mainLayout := &widget.MainLayout{
		// MainCtx is necessary when navigating back from space, otherwise all menu items are rendered
		Navigation: partial2.NewNavigationRail(ctx.MainCtx(), qq.infra, "dashboard", fabs),
		Content: &widget.DefaultLayout{
			AppBar:        qq.appBar(ctx),
			Content:       dashboardCardsContent,
			WithPoweredBy: false,
		},
	}

	return mainLayout, nil
}

func (qq *DashboardPage) appBar(ctx ctxx.Context) *widget.AppBar {
	return &widget.AppBar{
		Leading: &widget.Icon{
			Name: "dashboard",
		},
		LeadingAltMobile: partial2.NewNavigationRailToggle(),
		Title: &widget.AppBarTitle{
			Text: widget.T("Dashboard"),
		},
		Actions: []widget.IWidget{
			/*&wx.IconButton{
				Icon: "more_vert",
				Children: &wx.Menu{
					Items: []*wx.MenuItem{}, // TODO
				},
			},*/
		},
	}
}
