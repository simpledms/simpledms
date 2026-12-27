package managetenantusers

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	usermodel "github.com/simpledms/simpledms/model/tenant/user"
	"github.com/simpledms/simpledms/ui/util"
)

type UserContextMenuWidget struct {
	actions *Actions
}

func NewUserContextMenuWidget(actions *Actions) *UserContextMenuWidget {
	return &UserContextMenuWidget{
		actions: actions,
	}
}

func (qq *UserContextMenuWidget) Widget(
	ctx ctxx.Context,
	userx *enttenant.User,
	isOwningTenantAssignment bool,
	isLinkedToSSO bool,
) *widget.Menu {
	if ctx.TenantCtx().User.Role != tenantrole.Owner {
		return nil
	}
	isOwnUser := userx.AccountID == ctx.MainCtx().Account.ID

	// Member accounts are only removed from this organization; accounts owned by it are deleted.
	icon := "person_remove"
	label := widget.T("Remove")
	hxConfirm := widget.Tf(
		"Remove «%s» from the organization?", usermodel.NewUser(userx).Name(),
	).String(ctx)
	if isOwningTenantAssignment {
		icon = "delete"
		label = widget.T("Delete")
		hxConfirm = widget.Tf(
			"Remove «%s» from the organization and delete their account globally?",
			usermodel.NewUser(userx).Name(),
		).String(ctx)
	}

	items := []*widget.MenuItem{{
		LeadingIcon: "edit",
		Label:       widget.T("Edit"),
		HTMXAttrs: qq.actions.EditUserCmd.ModalLinkAttrs(
			qq.actions.EditUserCmd.Data(userx), "",
		),
	}}
	if isLinkedToSSO {
		items = append(items, &widget.MenuItem{
			LeadingIcon: "link_off",
			Label:       widget.T("Reset SSO link"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost: qq.actions.ResetSSOLinkCmd.Endpoint(),
				HxSwap: "none",
				HxVals: util.JSON(qq.actions.ResetSSOLinkCmd.Data(userx.PublicID.String())),
				HxConfirm: widget.T(
					"Reset the SSO link of this user? They are signed out and linked by email address at the next SSO sign-in. Unless SSO is required, their password and credentials work until then.",
				).String(ctx),
			},
		})
	}
	if isOwnUser {
		return &widget.Menu{Items: items}
	}
	items = append(items, &widget.MenuItem{
		LeadingIcon: icon,
		Label:       label,
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:    qq.actions.DeleteUserCmd.Endpoint(),
			HxSwap:    "none",
			HxVals:    util.JSON(qq.actions.DeleteUserCmd.Data(userx.PublicID.String())),
			HxConfirm: hxConfirm,
		},
	})

	return &widget.Menu{Items: items}
}
