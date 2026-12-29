package managetenantusers

import (
	"errors"
	"log"
	"net/http"

	"github.com/simpledms/simpledms/action/auth"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// ResetSSOLinkCmd lets a user be linked to another user of the identity provider, for example
// after they were created anew there.
type ResetSSOLinkCmd struct {
	infra             *common.Infra
	actions           *Actions
	connectionService *sso.ConnectionService
	*actionx.Config
	*autil.FormHelper[ResetSSOLinkCmdData]
}

func NewResetSSOLinkCmd(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
) *ResetSSOLinkCmd {
	config := actionx.NewConfig(actions.Route("reset-sso-link-cmd"), false)
	return &ResetSSOLinkCmd{
		infra:             infra,
		actions:           actions,
		connectionService: connectionService,
		Config:            config,
		FormHelper: autil.NewFormHelperX[ResetSSOLinkCmdData](
			infra,
			config,
			widget.T("Reset SSO link"),
			widget.T("Reset"),
		).SetDescription(func(*ResetSSOLinkCmdData) *widget.Text {
			return widget.T(
				"Reset the SSO link of this user? They are signed out and linked by email address at the next SSO sign-in. Unless SSO is required, their password and credentials work until then.",
			)
		}).SetExtraFields(auth.IdentityConfirmationFields),
	}
}

func (qq *ResetSSOLinkCmd) Data(userID string) *ResetSSOLinkCmdData {
	return &ResetSSOLinkCmdData{UserID: userID}
}

func (qq *ResetSSOLinkCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	data, err := autil.FormData[ResetSSOLinkCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	if err := auth.ConfirmIdentity(qq.infra, req, ctx.MainCtx()); err != nil {
		return err
	}

	userx, err := ctx.TenantCtx().TTx.User.Query().
		Where(user.PublicID(entx.NewCIText(data.UserID))).
		Only(ctx)
	if err != nil {
		if enttenant.IsNotFound(err) {
			return e.NewHTTPErrorf(http.StatusNotFound, "User not found.")
		}
		log.Println(err)
		return err
	}
	err = qq.connectionService.ResetLink(
		ctx,
		ctx.MainCtx().MainTx,
		ctx.TenantCtx().Tenant.ID,
		userx.AccountID,
	)
	if err != nil {
		if errors.Is(err, sso.ErrNotConfigured) {
			return e.NewHTTPErrorf(http.StatusBadRequest, "This user has no SSO link.")
		}
		return err
	}

	rw.AddRenderables(widget.NewSnackbarf("SSO link reset. The user is linked again at the next SSO sign-in."))
	rw.Header().Set("HX-Trigger", event.AccountUpdated.String())
	return nil
}
