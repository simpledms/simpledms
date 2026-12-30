package dashboard

import (
	"errors"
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

// SetSSOUserCreationCmd decides which users are created at their first SSO sign-in. No email
// domain means none.
type SetSSOUserCreationCmd struct {
	infra             *common.Infra
	actions           *Actions
	connectionService *sso.ConnectionService
	*actionx.Config
	*autil.FormHelper[SetSSOUserCreationCmdData]
}

func NewSetSSOUserCreationCmd(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
) *SetSSOUserCreationCmd {
	config := actionx.NewConfig(actions.Route("set-sso-user-creation-cmd"), false)
	return &SetSSOUserCreationCmd{
		infra:             infra,
		actions:           actions,
		connectionService: connectionService,
		Config:            config,
		FormHelper: autil.NewFormHelperX[SetSSOUserCreationCmdData](
			infra,
			config,
			widget.T("Create users automatically"),
			widget.T("Save"),
		).SetExtraFields(auth.IdentityConfirmationFields),
	}
}

func (qq *SetSSOUserCreationCmd) Data(emailDomains []string) *SetSSOUserCreationCmdData {
	return &SetSSOUserCreationCmdData{EmailDomains: strings.Join(emailDomains, ", ")}
}

func (qq *SetSSOUserCreationCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := requireSSOPlanAndOwner(qq.infra, ctx); err != nil {
		return err
	}
	// Only the form requires an email domain. "Turn off" sends none.
	data, err := autil.FormDataX[SetSSOUserCreationCmdData](rw, req, ctx, true)
	if err != nil {
		return err
	}
	emailDomains, err := sso.ParseEmailDomains(data.EmailDomains)
	if err != nil {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Please enter email domains such as example.com, separated by commas.",
		)
	}
	// Turning it off gives nobody access.
	if len(emailDomains) > 0 {
		if err := auth.ConfirmIdentity(qq.infra, req, ctx.MainCtx()); err != nil {
			return err
		}
	}
	err = qq.connectionService.SetUserCreationDomains(
		ctx,
		ctx.MainCtx().MainTx,
		ctx.TenantCtx().Tenant.ID,
		emailDomains,
	)
	if errors.Is(err, sso.ErrNotConfigured) {
		return e.NewHTTPErrorf(http.StatusBadRequest, "SSO is not available for this organization.")
	}
	if err != nil {
		return err
	}

	rw.Header().Set("HX-Trigger", event.SSOConnectionChanged.String())
	if len(emailDomains) == 0 {
		rw.AddRenderables(widget.NewSnackbarf("Users are no longer created automatically."))
	} else {
		rw.AddRenderables(widget.NewSnackbarf("Users are now created at their first SSO sign-in."))
	}
	return nil
}
