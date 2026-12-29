package dashboard

import (
	"errors"
	"log"
	"net/http"

	"github.com/simpledms/simpledms/action/auth"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type DeleteSSOConnectionCmd struct {
	infra             *common.Infra
	actions           *Actions
	connectionService *sso.ConnectionService
	*actionx.Config
	*autil.FormHelper[DeleteSSOConnectionCmdData]
}

func NewDeleteSSOConnectionCmd(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
) *DeleteSSOConnectionCmd {
	config := actionx.NewConfig(actions.Route("delete-sso-connection-cmd"), false)
	return &DeleteSSOConnectionCmd{
		infra:             infra,
		actions:           actions,
		connectionService: connectionService,
		Config:            config,
		FormHelper: autil.NewFormHelperX[DeleteSSOConnectionCmdData](
			infra,
			config,
			widget.T("Remove SSO"),
			widget.T("Remove"),
		).SetDescription(func(*DeleteSSOConnectionCmdData) *widget.Text {
			return widget.T(
				"Remove the SSO connection of this organization? Users who signed in with SSO are signed out and need a password or passkey afterwards. Passwords, MCP and WebDAV credentials also work again for users who are disabled at the identity provider. Delete these users first.",
			)
		}).SetExtraFields(auth.IdentityConfirmationFields),
	}
}

func (qq *DeleteSSOConnectionCmd) Data() *DeleteSSOConnectionCmdData {
	return &DeleteSSOConnectionCmdData{}
}

func (qq *DeleteSSOConnectionCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	if _, err := autil.FormData[DeleteSSOConnectionCmdData](rw, req, ctx); err != nil {
		return err
	}
	if err := auth.ConfirmIdentity(qq.infra, req, ctx.MainCtx()); err != nil {
		return err
	}
	sessionHash, err := currentSessionHash(req)
	if err != nil {
		return err
	}
	err = qq.connectionService.Delete(
		ctx,
		ctx.MainCtx().MainTx,
		ctx.TenantCtx().Tenant.ID,
		sessionHash,
	)
	if err != nil {
		if errors.Is(err, sso.ErrNotConfigured) {
			return e.NewHTTPErrorf(http.StatusBadRequest, "SSO is not available for this organization.")
		}
		log.Println(err)
		return err
	}
	err = notifyOwnersOfSSOChange(qq.infra, ctx, widget.Tf(
		"The SSO connection of the organization «%s» was removed by %s.",
		ctx.TenantCtx().Tenant.Name,
		ctx.MainCtx().Account.Email.String(),
	))
	if err != nil {
		return err
	}

	rw.Header().Set("HX-Trigger", event.SSOConnectionChanged.String())
	rw.AddRenderables(widget.NewSnackbarf("SSO connection removed."))
	return nil
}
