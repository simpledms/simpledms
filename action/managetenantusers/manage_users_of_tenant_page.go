package managetenantusers

import (
	"errors"
	"log"

	acommon "github.com/simpledms/simpledms/action/common"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/ui/renderable"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/util/httpx"
)

type ManageUsersOfTenantPage struct {
	acommon.Page
	infra   *common.Infra
	actions *Actions
}

func NewManageUsersOfTenantPage(infra *common.Infra, actions *Actions) *ManageUsersOfTenantPage {
	return &ManageUsersOfTenantPage{
		infra:   infra,
		actions: actions,
	}
}

func (qq *ManageUsersOfTenantPage) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	state := autil.StateX[ManageUsersOfTenantPageState](rw, req)
	return qq.Render(rw, req, ctx, qq.infra, "Users", qq.Widget(ctx, state))
}

func (qq *ManageUsersOfTenantPage) Widget(ctx ctxx.Context, state *ManageUsersOfTenantPageState) renderable.Renderable {
	fabs := []*widget.FloatingActionButton{
		{
			Icon: "add",
			Child: []widget.IWidget{
				widget.NewIcon("add"),
				widget.T("Create user"),
			},
			HTMXAttrs: qq.actions.CreateUserCmd.ModalLinkAttrs(
				qq.actions.CreateUserCmd.Data(tenantrole.User, "", "", "", ctx.MainCtx().Account.Language),
				"",
			),
		},
	}

	return &widget.MainLayout{
		Navigation: partial2.NewNavigationRail(
			ctx,
			qq.infra,
			partial2.TenantUsersNavigationRailValue(ctx.TenantCtx().TenantID),
			fabs,
		),
		Content: &widget.DefaultLayout{
			AppBar:  qq.appBar(ctx),
			Content: qq.content(ctx, state),
		},
	}
}

// content reminds owners with SSO that disabling a user at the provider is not enough.
func (qq *ManageUsersOfTenantPage) content(ctx ctxx.Context, state *ManageUsersOfTenantPageState) widget.IWidget {
	list := qq.actions.UserListPartial.Widget(ctx, &state.UserListPartialState)
	_, err := sso.NewConnectionService().ByTenantID(ctx, ctx.MainCtx().MainTx, ctx.TenantCtx().Tenant.ID)
	if err != nil {
		if !errors.Is(err, sso.ErrNotConfigured) {
			log.Println(err)
		}
		return list
	}
	return []widget.IWidget{
		&widget.Column{
			MarginY:          widget.Margin3,
			NoOverflowHidden: true,
			AutoHeight:       true,
			Children: widget.T(
				"When somebody leaves, delete them here, too. Disabling them at the identity provider is not enough.",
			).SetWrap(),
		},
		list,
	}
}

func (qq *ManageUsersOfTenantPage) appBar(ctx ctxx.Context) *widget.AppBar {
	return &widget.AppBar{
		Leading: &widget.Icon{
			Name: "person",
		},
		LeadingAltMobile: partial2.NewNavigationRailToggle(),
		Title: &widget.AppBarTitle{
			Text: widget.T("Users"),
		},
		Actions: []widget.IWidget{
			/*&wx.IconButton{
				Icon: "more_vert",
				Children: &wx.Menu{
					Items: []*wx.MenuItem{}, // TODO
				},
			},
			*/
		},
	}
}
