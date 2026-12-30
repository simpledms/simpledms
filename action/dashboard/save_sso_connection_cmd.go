package dashboard

import (
	"errors"
	"log"
	"net/http"
	"strings"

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

// SaveSSOConnectionCmd connects the current organization to its identity provider.
type SaveSSOConnectionCmd struct {
	infra             *common.Infra
	actions           *Actions
	oidcClient        *sso.OIDCClient
	connectionService *sso.ConnectionService
	*actionx.Config
	*autil.FormHelper[SaveSSOConnectionCmdData]
}

func NewSaveSSOConnectionCmd(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
) *SaveSSOConnectionCmd {
	config := actionx.NewConfig(actions.Route("save-sso-connection-cmd"), false)
	return &SaveSSOConnectionCmd{
		infra:             infra,
		actions:           actions,
		oidcClient:        sso.NewOIDCClient(!infra.SystemConfig().IsSaaSModeEnabled()),
		connectionService: connectionService,
		Config:            config,
		FormHelper: autil.NewFormHelperX[SaveSSOConnectionCmdData](
			infra,
			config,
			widget.T("SSO connection"),
			widget.T("Save"),
		).SetExtraFields(auth.IdentityConfirmationFields),
	}
}

// publicOriginRequiredText is shown instead of the setup, because the provider needs the public
// address of SimpleDMS.
func publicOriginRequiredText() *widget.Text {
	return widget.T(
		"SSO requires a public origin. Please ask your administrator to set SIMPLEDMS_PUBLIC_ORIGIN.",
	)
}

func requireSSOPlanAndOwner(infra *common.Infra, ctx ctxx.Context) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	if !sso.PlanAllowsSSO(infra.SystemConfig().IsSaaSModeEnabled(), ctx.TenantCtx().Tenant.Plan) {
		return e.NewHTTPErrorf(http.StatusForbidden, auth.SSOPlanText)
	}
	return nil
}

func ssoLicenseRequiredText() *widget.Text {
	return widget.T("To set up SSO or change the issuer or client ID, ask your administrator to set SIMPLEDMS_LICENSE_KEY to a valid SimpleDMS Business key.")
}

func (qq *SaveSSOConnectionCmd) Data(issuer, clientID string) *SaveSSOConnectionCmdData {
	return &SaveSSOConnectionCmdData{
		Issuer:   issuer,
		ClientID: clientID,
	}
}

func (qq *SaveSSOConnectionCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := requireSSOPlanAndOwner(qq.infra, ctx); err != nil {
		return err
	}
	data, err := autil.FormData[SaveSSOConnectionCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	// The provider can sign in all accounts of the organization, also the one of the owner.
	if err := auth.ConfirmIdentity(qq.infra, req, ctx.MainCtx()); err != nil {
		return err
	}
	if qq.infra.SystemConfig().PublicOrigin() == "" {
		return e.NewHTTPErrorf(http.StatusBadRequest, "%s", publicOriginRequiredText())
	}

	issuer := strings.TrimSpace(data.Issuer)
	if err := qq.oidcClient.ValidateIssuer(issuer); err != nil {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Please enter a valid issuer URL that starts with https://.")
	}
	sessionHash, err := currentSessionHash(req)
	if err != nil {
		return err
	}
	err = qq.connectionService.Save(
		ctx,
		ctx.MainCtx().MainTx,
		ctx.TenantCtx().Tenant.ID,
		issuer,
		strings.TrimSpace(data.ClientID),
		data.ClientSecret,
		sessionHash,
		qq.infra.SystemConfig().CanConfigureSSO(),
	)
	if errors.Is(err, sso.ErrLicenseRequired) {
		return e.NewHTTPErrorf(http.StatusForbidden, "%s", ssoLicenseRequiredText())
	}
	if err != nil {
		log.Println(err)
		return err
	}
	err = notifyOwnersOfSSOChange(qq.infra, ctx, widget.Tf(
		"The SSO connection of the organization «%s» was saved by %s. The identity provider is %s.",
		ctx.TenantCtx().Tenant.Name,
		ctx.MainCtx().Account.Email.String(),
		issuer,
	))
	if err != nil {
		return err
	}

	rw.Header().Set("HX-Trigger", event.SSOConnectionChanged.String())
	rw.AddRenderables(widget.NewSnackbarf("SSO connection saved."))
	return nil
}
