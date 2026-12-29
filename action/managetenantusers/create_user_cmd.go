package managetenantusers

import (
	"errors"
	"net/http"

	"github.com/simpledms/simpledms/action/auth"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/sso"
	tenantusermodel "github.com/simpledms/simpledms/model/main/tenantuser"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type CreateUserCmd struct {
	infra             *common.Infra
	actions           *Actions
	connectionService *sso.ConnectionService
	*actionx.Config
	*autil.FormHelper[CreateUserCmdData]
}

func NewCreateUserCmd(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
) *CreateUserCmd {
	config := actionx.NewConfig(actions.Route("create-user-cmd"), false)
	return &CreateUserCmd{
		infra:             infra,
		actions:           actions,
		connectionService: connectionService,
		Config:            config,
		FormHelper: autil.NewFormHelperX[CreateUserCmdData](
			infra,
			config,
			widget.T("Create user"),
			widget.T("Create"),
		).SetExtraFields(auth.IdentityConfirmationFields),
	}
}

func (qq *CreateUserCmd) Data(
	role tenantrole.TenantRole,
	email, firstName, lastName string,
	language language.Language,
) *CreateUserCmdData {
	return &CreateUserCmdData{
		Role:      role,
		Email:     email,
		FirstName: firstName,
		LastName:  lastName,
		Language:  language,
	}
}

func (qq *CreateUserCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[CreateUserCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	if !ctx.IsTenantCtx() {
		return e.NewHTTPErrorf(http.StatusBadRequest, "You are not allowed to create users. No organization selected.")
	}
	if ctx.TenantCtx().User.Role != tenantrole.Owner {
		return e.NewHTTPErrorf(http.StatusForbidden, "You are not allowed to create users because you are not the owner.")
	}

	// With a stolen session, somebody could create a user for themselves and give it access to all Spaces.
	if err := auth.ConfirmIdentity(qq.infra, req, ctx.MainCtx()); err != nil {
		return err
	}

	err = tenantusermodel.Create(
		ctx,
		tenantusermodel.NewInvitationLimit(qq.infra.SystemConfig().IsSaaSModeEnabled()),
		data.Role,
		data.Email,
		data.FirstName,
		data.LastName,
		data.Language,
		qq.infra.SystemConfig().AbsoluteURL("/"),
		qq.infra.SystemConfig().AbsoluteURL(route.OrganizationSignInPage(ctx.TenantCtx().TenantID)),
	)
	if err != nil {
		return err
	}

	connection, err := qq.connectionService.ByTenantID(ctx, ctx.MainCtx().MainTx, ctx.TenantCtx().Tenant.ID)
	if err != nil && !errors.Is(err, sso.ErrNotConfigured) {
		return err
	}
	if err == nil && connection.IsRequired {
		if data.Role == tenantrole.Owner {
			rw.AddRenderables(widget.NewSnackbarf(
				"User created. The link to sign in with SSO was sent by email. Owners can access all Spaces without further setup.",
			))
		} else {
			rw.AddRenderables(widget.NewSnackbarf(
				"User created. The link to sign in with SSO was sent by email. Next, assign the user to a Space.",
			))
		}
	} else if data.Role == tenantrole.Owner {
		rw.AddRenderables(widget.NewSnackbarf(
			"User created. The password was sent by email. Owners can access all Spaces without further setup.",
		))
	} else {
		rw.AddRenderables(widget.NewSnackbarf(
			"User created. The password was sent by email. Next, assign the user to a Space.",
		))
	}

	rw.Header().Set("HX-Trigger", event.UserCreated.String())

	return nil
}
