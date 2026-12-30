package managetenantusers

import (
	"cmp"
	"log"
	"slices"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/sso"
	usermodel "github.com/simpledms/simpledms/model/tenant/user"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/collatex"
	"github.com/simpledms/simpledms/util/httpx"
)

type UserListPartial struct {
	infra             *common.Infra
	actions           *Actions
	connectionService *sso.ConnectionService
	*actionx.Config
}

func NewUserListPartial(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
) *UserListPartial {
	return &UserListPartial{
		infra:             infra,
		actions:           actions,
		connectionService: connectionService,
		Config:            actionx.NewConfig("user-list-partial", true),
	}
}

func (qq *UserListPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	state := autil.StateX[UserListPartialState](rw, req)
	return qq.infra.Renderer().Render(rw, ctx, qq.Widget(ctx, state))
}

func (qq *UserListPartial) Widget(ctx ctxx.Context, state *UserListPartialState) *widget.List {
	var listItems []*widget.ListItem

	// TODO filtered by tenant?
	users := ctx.TenantCtx().TTx.User.Query().AllX(ctx)
	compare := collatex.NewCompare(ctx.MainCtx().LanguageBCP47)
	slices.SortStableFunc(users, func(a, b *enttenant.User) int {
		return cmp.Or(compare(a.LastName, b.LastName), compare(a.FirstName, b.FirstName))
	})

	accountIDs := make([]int64, 0, len(users))
	for _, userx := range users {
		accountIDs = append(accountIDs, userx.AccountID)
	}

	isOwningTenantByAccountID := make(map[int64]bool, len(accountIDs))
	if len(accountIDs) > 0 {
		assignments, err := ctx.MainCtx().MainTx.TenantAccountAssignment.Query().
			Where(
				tenantaccountassignment.TenantID(ctx.TenantCtx().Tenant.ID),
				tenantaccountassignment.AccountIDIn(accountIDs...),
			).
			All(ctx)
		if err != nil {
			log.Println(err)
		} else {
			for _, assignment := range assignments {
				isOwningTenantByAccountID[assignment.AccountID] = assignment.IsOwningTenant
			}
		}
	}
	isLinkedByAccountID, err := qq.connectionService.LinkedAccountIDs(
		ctx,
		ctx.MainCtx().MainTx,
		ctx.TenantCtx().Tenant.ID,
	)
	if err != nil {
		log.Println(err)
	}
	for _, userx := range users {
		userm := usermodel.NewUser(userx)
		isOwningTenantAssignment := isOwningTenantByAccountID[userx.AccountID]

		leading := widget.NewIcon("person")
		if userx.Role == tenantrole.Owner {
			leading = widget.NewIcon("manage_accounts")
		}

		supportingText := widget.T(userx.Role.String())
		if userm.NameSecondLine() != "" {
			supportingText = widget.Tf("%s · %s", widget.Tu(userm.NameSecondLine()), supportingText)
		}
		if !isOwningTenantAssignment {
			supportingText = widget.Tf(
				"%s · %s", supportingText, widget.T("Account of another organization"),
			)
		}

		listItems = append(listItems, &widget.ListItem{
			Leading:        leading,
			Headline:       widget.Tu(userm.Name()),
			SupportingText: supportingText,
			ContextMenu: NewUserContextMenuWidget(qq.actions).Widget(
				ctx,
				userx,
				isOwningTenantAssignment,
				isLinkedByAccountID[userx.AccountID],
			),
		})
	}

	return &widget.List{
		Widget: widget.Widget[widget.List]{
			ID: qq.id(),
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxTrigger: event.HxTrigger(
				event.UserCreated,
				event.UserDeleted,
				event.UserUpdated,
				event.AccountUpdated,
			),
			HxPost:   qq.Endpoint(),
			HxTarget: "#" + qq.id(),
			HxSwap:   "outerHTML",
		},
		Children: listItems,
	}
}

func (qq *UserListPartial) id() string {
	return "userListPartial"
}
