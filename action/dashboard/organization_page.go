package dashboard

import (
	"github.com/simpledms/simpledms/action/auth"
	acommon "github.com/simpledms/simpledms/action/common"
	"github.com/simpledms/simpledms/action/spaces"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/httpx"
)

// OrganizationPage is an organization's own page: Organization in the navigation, Dashboard
// in its headline. It lists the Spaces the user can access, filtered by the search field of
// its app bar, after the account tasks that need attention.
type OrganizationPage struct {
	acommon.Page
	infra   *common.Infra
	actions *Actions
}

func NewOrganizationPage(infra *common.Infra, actions *Actions) *OrganizationPage {
	return &OrganizationPage{
		infra:   infra,
		actions: actions,
	}
}

func (qq *OrganizationPage) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	state := autil.StateX[spaces.SpaceCardsPartialState](rw, req)
	auth.AddSSONotice(rw, req)
	return qq.Render(rw, req, ctx, qq.infra, "Dashboard", qq.Widget(ctx, state))
}

func (qq *OrganizationPage) Widget(ctx ctxx.Context, state *spaces.SpaceCardsPartialState) renderable.Renderable {
	tenantID := ctx.TenantCtx().TenantID
	spacesActions := qq.actions.Spaces

	var fabs []*widget.FloatingActionButton
	if ctx.TenantCtx().User.Role == tenantrole.Owner {
		fabs = append(fabs, &widget.FloatingActionButton{
			Icon: "add",
			Child: []widget.IWidget{
				widget.NewIcon("add"),
				widget.T("Create Space"),
			},
			HTMXAttrs: spacesActions.CreateSpaceDialog.ModalLinkAttrs(
				tenantID,
				spacesActions.CreateSpaceDialog.Data("", ""),
			),
		})
	}

	return &widget.MainLayout{
		Navigation: partial2.NewNavigationRail(
			ctx,
			qq.infra,
			partial2.SpacesNavigationRailValue(tenantID),
			fabs,
		),
		Content: &widget.DefaultLayout{
			AppBar: &widget.AppBar{
				Leading:          widget.NewIcon("dashboard"),
				LeadingAltMobile: partial2.NewNavigationRailToggle(),
				Title:            &widget.AppBarTitle{Text: widget.T("Dashboard")},
				Search: &widget.Search{
					Widget: widget.Widget[widget.Search]{
						ID: "spaceSearch",
					},
					Name:           "SearchQuery",
					Value:          state.SearchQuery,
					SupportingText: widget.T("Search Spaces"),
					HTMXAttrs: widget.HTMXAttrs{
						// keeps the query in the URL, see SpaceCardsPartialState
						HxOn: event.SearchQueryUpdated.HxOnWithSearchQueryParamAndRankSortReset("input", "q"),
					},
				},
			},
			Content: &widget.Container{
				GapY: true,
				Child: []widget.IWidget{
					qq.openTasks(ctx),
					spacesActions.SpaceCardsPartial.Widget(ctx, state),
				},
			},
		},
	}
}

// openTasks shows the account's open tasks, such as setting a password. It reloads itself
// from the page when a task is done.
func (qq *OrganizationPage) openTasks(ctx ctxx.Context) *widget.Container {
	const id = "organizationOpenTasks"
	container := &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: id,
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxGet: route2.SpacesRoot(ctx.TenantCtx().TenantID),
			HxTrigger: event.HxTrigger(
				event.InitialPasswordSet,
				event.TemporaryPasswordCleared,
				event.PasswordChanged,
			),
			HxTarget:  "#" + id,
			HxSelect:  "#" + id,
			HxSwap:    "outerHTML",
			HxPushURL: "false",
		},
	}
	if cards := qq.actions.DashboardCardsPartial.OpenTaskCards(ctx); len(cards) > 0 {
		container.Child = &widget.Grid{
			Heading:  widget.H(widget.HeadingTypeTitleMd, widget.T("Open tasks")),
			Children: cards,
		}
	}
	return container
}
