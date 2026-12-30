package dashboard

import (
	"errors"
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

// ToggleSSORequirementCmd decides whether the accounts of the current organization must use SSO.
type ToggleSSORequirementCmd struct {
	infra             *common.Infra
	actions           *Actions
	connectionService *sso.ConnectionService
	*actionx.Config
	*autil.FormHelper[ToggleSSORequirementCmdData]
}

func NewToggleSSORequirementCmd(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
) *ToggleSSORequirementCmd {
	config := actionx.NewConfig(actions.Route("toggle-sso-requirement-cmd"), false)
	return &ToggleSSORequirementCmd{
		infra:             infra,
		actions:           actions,
		connectionService: connectionService,
		Config:            config,
		FormHelper: autil.NewFormHelperX[ToggleSSORequirementCmdData](
			infra,
			config,
			widget.T("Single sign-on (SSO)"),
			widget.T("Confirm"),
		).SetDescription(func(data *ToggleSSORequirementCmdData) *widget.Text {
			if data.IsRequired {
				return widget.Tf(
					"Require SSO for this organization? Users can no longer sign in with a password, and other sessions without SSO are signed out. MCP and WebDAV credentials stop working for users who have not signed in with SSO in the last %d days, until they do. Owners can still use a passkey and keep their credentials.",
					sso.CredentialConfirmationDays,
				)
			}
			return widget.T("Make SSO optional for this organization? Users who have never signed in with SSO can use a password again.")
		}).SetExtraFields(auth.IdentityConfirmationFields),
	}
}

func (qq *ToggleSSORequirementCmd) Data(isRequired bool) *ToggleSSORequirementCmdData {
	return &ToggleSSORequirementCmdData{IsRequired: isRequired}
}

func (qq *ToggleSSORequirementCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := requireSSOPlanAndOwner(qq.infra, ctx); err != nil {
		return err
	}
	data, err := autil.FormData[ToggleSSORequirementCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	if err := auth.ConfirmIdentity(qq.infra, req, ctx.MainCtx()); err != nil {
		return err
	}

	mainCtx := ctx.MainCtx()
	tenantID := ctx.TenantCtx().Tenant.ID
	if data.IsRequired {
		sessionHash, sessionErr := currentSessionHash(req)
		if sessionErr != nil {
			return sessionErr
		}
		err = qq.connectionService.Require(
			ctx,
			mainCtx.MainTx,
			tenantID,
			mainCtx.Account,
			sessionHash,
		)
	} else {
		err = qq.connectionService.StopRequiring(ctx, mainCtx.MainTx, tenantID)
	}
	switch {
	case errors.Is(err, sso.ErrNotConfigured):
		return e.NewHTTPErrorf(http.StatusBadRequest, "SSO is not available for this organization.")
	case errors.Is(err, sso.ErrNotVerified):
		return e.NewHTTPErrorf(http.StatusBadRequest, "Please test the SSO connection first.")
	case errors.Is(err, sso.ErrNoFallback):
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Please register a passkey for your account first. You need it to sign in if the identity provider fails.",
		)
	case err != nil:
		return err
	}
	tenantName, changedBy := ctx.TenantCtx().Tenant.Name, mainCtx.Account.Email.String()
	change := widget.Tf(
		"SSO is now optional for the organization «%s». The change was made by %s.", tenantName, changedBy,
	)
	if data.IsRequired {
		change = widget.Tf(
			"SSO is now required for the organization «%s». The change was made by %s.", tenantName, changedBy,
		)
	}
	if err := notifyOwnersOfSSOChange(qq.infra, ctx, change); err != nil {
		return err
	}

	rw.Header().Set("HX-Trigger", event.SSOConnectionChanged.String())
	if data.IsRequired {
		rw.AddRenderables(widget.NewSnackbarf("SSO is now required. Other sessions without SSO were signed out."))
	} else {
		rw.AddRenderables(widget.NewSnackbarf("SSO is now optional."))
	}
	return nil
}
