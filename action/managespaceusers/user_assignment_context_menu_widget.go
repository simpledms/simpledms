package managespaceusers

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/common/spacerole"
	usermodel "github.com/simpledms/simpledms/model/tenant/user"
	"github.com/simpledms/simpledms/ui/util"
)

type UserAssignmentContextMenuWidget struct {
	actions *Actions
}

func NewUserAssignmentContextMenuWidget(actions *Actions) *UserAssignmentContextMenuWidget {
	return &UserAssignmentContextMenuWidget{
		actions: actions,
	}
}

func (qq *UserAssignmentContextMenuWidget) Widget(ctx ctxx.Context, userAssignment *enttenant.SpaceUserAssignment) *widget.Menu {
	var items []*widget.MenuItem

	isOwnAssignment := userAssignment.UserID == ctx.SpaceCtx().User.ID
	if ctx.SpaceCtx().UserRoleInSpace() == spacerole.Owner && !isOwnAssignment {
		items = append(items, &widget.MenuItem{
			LeadingIcon: "person_remove",
			Label:       widget.T("Unassign"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost: qq.actions.UnassignUserFromSpaceCmd.Endpoint(),
				HxSwap: "none",
				HxVals: util.JSON(qq.actions.UnassignUserFromSpaceCmd.Data(userAssignment.ID)),
				HxConfirm: widget.Tf(
					"Unassign «%s» from this Space?",
					usermodel.NewUser(userAssignment.Edges.User).Name(),
				).String(ctx),
			},
		})
	}

	if len(items) == 0 {
		return nil
	}

	return &widget.Menu{
		Items: items,
	}
}
