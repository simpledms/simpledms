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
}

func NewToggleSSORequirementCmd(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
) *ToggleSSORequirementCmd {
	return &ToggleSSORequirementCmd{
		infra:             infra,
		actions:           actions,
		connectionService: connectionService,
		Config:            actionx.NewConfig(actions.Route("toggle-sso-requirement-cmd"), false),
	}
}

func (qq *ToggleSSORequirementCmd) Data(isRequired bool) *ToggleSSORequirementCmdData {
	return &ToggleSSORequirementCmdData{IsRequired: isRequired}
}

func (qq *ToggleSSORequirementCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	if err := auth.EnsureRecentSignIn(req, ctx.MainCtx()); err != nil {
		return err
	}
	data, err := autil.FormData[ToggleSSORequirementCmdData](rw, req, ctx)
	if err != nil {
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
