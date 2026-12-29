package dashboard

import (
	"log"
	"net/http"

	"github.com/simpledms/simpledms/action/auth"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/entx"
	tenantmodel "github.com/simpledms/simpledms/model/main/tenant"
	"github.com/simpledms/simpledms/model/main/tenantaccess"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type ToggleTenantPasskeyEnforcementCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[ToggleTenantPasskeyEnforcementCmdData]
}

func NewToggleTenantPasskeyEnforcementCmd(
	infra *common.Infra,
	actions *Actions,
) *ToggleTenantPasskeyEnforcementCmd {
	config := actionx.NewConfig(actions.Route("toggle-tenant-passkey-enforcement-cmd"), false)
	return &ToggleTenantPasskeyEnforcementCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
		FormHelper: autil.NewFormHelperX[ToggleTenantPasskeyEnforcementCmdData](
			infra,
			config,
			wx.T("Passkey enforcement"),
			wx.T("Confirm"),
		).SetDescription(func(data *ToggleTenantPasskeyEnforcementCmdData) *wx.Text {
			if data.EnforcePasskeys {
				return wx.T(
					"Enable passkey enforcement for this organization? Members need a passkey to continue, and other sessions without SSO are signed out.",
				)
			}
			return wx.T("Disable passkey enforcement for this organization? Members can use passwords again if allowed.")
		}).SetExtraFields(auth.IdentityConfirmationFields),
	}
}

func (qq *ToggleTenantPasskeyEnforcementCmd) Data(
	tenantPublicID string,
	enforcePasskeys bool,
) *ToggleTenantPasskeyEnforcementCmdData {
	return &ToggleTenantPasskeyEnforcementCmdData{
		TenantID:        tenantPublicID,
		EnforcePasskeys: enforcePasskeys,
	}
}

func (qq *ToggleTenantPasskeyEnforcementCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	mainCtx, err := qq.actions.AuthActions.RequireMainCtx(ctx, "You must be signed in to manage organizations.")
	if err != nil {
		return err
	}

	data, err := autil.FormData[ToggleTenantPasskeyEnforcementCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	tenantx, err := mainCtx.MainTx.Tenant.Query().
		Where(
			tenant.PublicID(entx.NewCIText(data.TenantID)),
			tenant.HasAccountAssignmentWith(
				tenantaccountassignment.AccountID(mainCtx.Account.ID),
			),
		).
		Only(mainCtx)
	if err != nil {
		if entmain.IsNotFound(err) {
			return e.NewHTTPErrorf(http.StatusNotFound, "Organization not found.")
		}

		return e.NewHTTPErrorf(http.StatusNotFound, "Organization not found.")
	}

	isActiveOwner, err := tenantaccess.NewTenantAccessService().IsActiveTenantOwner(
		mainCtx,
		mainCtx.MainTx,
		mainCtx.Account.ID,
		tenantx.ID,
	)
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not verify organization access.")
	}
	if !isActiveOwner {
		return e.NewHTTPErrorf(http.StatusForbidden, "Only owners can change passkey enforcement.")
	}

	if err := auth.ConfirmIdentity(qq.infra, req, mainCtx); err != nil {
		return err
	}
	if data.EnforcePasskeys && !mainCtx.IsSSOSession && !mainCtx.Account.PasskeyLoginEnabled {
		// The policy would keep the owner from turning it off again.
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Please register a passkey for your account first.",
		)
	}

	mainCtx.MainTx.Tenant.UpdateOneID(tenantx.ID).
		SetPasskeyAuthEnforced(data.EnforcePasskeys).
		SaveX(mainCtx)
	if data.EnforcePasskeys && !tenantx.PasskeyAuthEnforced {
		// Sessions do not tell who signed in with a password.
		sessionHash, err := currentSessionHash(req)
		if err != nil {
			return err
		}
		err = tenantmodel.NewTenant(tenantx).SignOutMembers(mainCtx, sessionHash)
		if err != nil {
			return err
		}
	}

	rw.Header().Set("HX-Trigger", event.AccountUpdated.String())
	if data.EnforcePasskeys {
		rw.AddRenderables(wx.NewSnackbarf("Passkey enforcement enabled for organization."))
	} else {
		rw.AddRenderables(wx.NewSnackbarf("Passkey enforcement disabled for organization."))
	}

	return nil
}
