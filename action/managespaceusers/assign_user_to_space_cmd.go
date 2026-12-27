package managespaceusers

import (
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/common/spacerole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	spacemodel "github.com/simpledms/simpledms/model/tenant/space"
	usermodel "github.com/simpledms/simpledms/model/tenant/user"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type AssignUserToSpaceCmd struct {
	infra           *common.Infra
	actions         *Actions
	spaceRepository *spacemodel.EntSpaceRepository
	*actionx.Config
	*autil.FormHelper[AssignUserToSpaceCmdData]
}

func NewAssignUserToSpaceCmd(infra *common.Infra, actions *Actions) *AssignUserToSpaceCmd {
	config := actionx.NewConfig(actions.Route("assign-user-to-space-cmd"), false)
	return &AssignUserToSpaceCmd{
		infra:           infra,
		actions:         actions,
		spaceRepository: spacemodel.NewEntSpaceRepository(),
		Config:          config,
		FormHelper: autil.NewFormHelperX[AssignUserToSpaceCmdData](
			infra,
			config,
			widget.T("Assign user to Space"),
			widget.T("Assign"),
		),
	}
}

func (qq *AssignUserToSpaceCmd) Data() *AssignUserToSpaceCmdData {
	return &AssignUserToSpaceCmdData{}
}

func (qq *AssignUserToSpaceCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[AssignUserToSpaceCmdFormData](rw, req, ctx)
	if err != nil {
		return err
	}

	if err := qq.requireSpaceOwner(ctx); err != nil {
		return err
	}

	err = spacemodel.NewSpace(ctx.SpaceCtx().Space).AssignUser(ctx, data.UserID, data.Role)
	if err != nil {
		return mapSpaceError(err)
	}

	// TODO send message to user via Chat?
	rw.AddRenderables(widget.NewSnackbarf("User assigned to Space."))
	rw.Header().Set("HX-Trigger", event.UserAssignedToSpace.String())

	return nil
}

func (qq *AssignUserToSpaceCmd) FormHandler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormDataX[AssignUserToSpaceCmdFormData](rw, req, ctx, true)
	if err != nil {
		return err
	}

	// The form lists the names and email addresses of all users outside the Space.
	if err := qq.requireSpaceOwner(ctx); err != nil {
		return err
	}

	unassignedUsers, err := qq.spaceRepository.UnassignedUsers(ctx, ctx.SpaceCtx().Space.ID)
	if err != nil {
		log.Println(err)
		return err
	}

	return qq.infra.Renderer().Render(rw, ctx,
		qq.Form(
			ctx,
			data,
			unassignedUsers,
			actionx.ResponseWrapper(req.URL.Query().Get("wrapper")),
		),
	)
}

func (qq *AssignUserToSpaceCmd) requireSpaceOwner(ctx ctxx.Context) error {
	if !ctx.IsSpaceCtx() {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"No Space selected. Please select a Space first.",
		)
	}
	if ctx.SpaceCtx().UserRoleInSpace() != spacerole.Owner {
		return e.NewHTTPErrorf(
			http.StatusForbidden,
			"You are not allowed to assign users to Spaces because you aren't the owner.",
		)
	}
	return nil
}

func (qq *AssignUserToSpaceCmd) Form(
	ctx ctxx.Context,
	data *AssignUserToSpaceCmdFormData,
	unassignedUsers []*enttenant.User,
	wrapper actionx.ResponseWrapper,
) renderable.Renderable {
	if len(unassignedUsers) == 0 {
		return autil.WrapWidgetWithID(
			widget.T("Assign user to Space"),
			nil,
			qq.emptyState(ctx),
			wrapper,
			widget.DialogLayoutStable,
			qq.popoverID(),
			"",
		)
	}

	if data.Role == spacerole.SpaceRole(0) {
		data.Role = spacerole.User
	}

	form := &widget.Form{
		Widget: widget.Widget[widget.Form]{
			ID: qq.formID(),
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.Endpoint(),
			HxSwap: "none",
		},
		Children: []widget.IWidget{
			&widget.Container{
				GapY: true,
				Child: []widget.IWidget{
					widget.NewFormFields(ctx, data),
					qq.userList(unassignedUsers),
				},
			},
		},
	}

	return autil.WrapWidgetWithID(
		widget.T("Assign user to Space"),
		widget.T("Assign"),
		form,
		wrapper,
		widget.DialogLayoutStable,
		qq.popoverID(),
		qq.formID(),
	)
}

func (qq *AssignUserToSpaceCmd) popoverID() string {
	return "assignUserToSpacePopover"
}

func (qq *AssignUserToSpaceCmd) formID() string {
	return "assignUserToSpaceForm"
}

func (qq *AssignUserToSpaceCmd) emptyState(ctx ctxx.Context) *widget.EmptyState {
	emptyState := &widget.EmptyState{
		Headline: widget.T("All users of the organization are already assigned."),
	}
	if ctx.TenantCtx().User.Role != tenantrole.Owner {
		emptyState.Description = widget.T("Organization owners can create users.")
		return emptyState
	}
	emptyState.Actions = []widget.IWidget{
		&widget.Button{
			Label: widget.T("Manage users"),
			Icon:  widget.NewIcon("person"),
			HTMXAttrs: widget.HTMXAttrs{
				HxGet: route.ManageUsersOfTenant(ctx.TenantCtx().TenantID),
				HxOn:  event.CloseDialog.HxOn("click"),
			},
		},
	}
	return emptyState
}

func (qq *AssignUserToSpaceCmd) userList(unassignedUsers []*enttenant.User) widget.IWidget {
	// TODO implement pagination?
	var items []*widget.ListItem
	for _, unassignedUser := range unassignedUsers {
		userm := usermodel.NewUser(unassignedUser)
		items = append(items, &widget.ListItem{
			RadioGroupName: "UserID",
			RadioValue:     unassignedUser.PublicID.String(),
			Headline:       widget.Tu(userm.Name()),
			SupportingText: widget.Tu(userm.NameSecondLine()),
			Leading:        widget.NewIcon("person"),
		})
	}

	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.userListID(),
		},
		Children: &widget.List{
			Children: items,
		},
	}
}

func (qq *AssignUserToSpaceCmd) userListID() string {
	return "userList"
}
