package auth

import (
	"errors"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// SSOSignInCmd sends a visitor to the sign-in of the organization that owns their account.
type SSOSignInCmd struct {
	infra              *common.Infra
	actions            *Actions
	connectionService  *sso.ConnectionService
	requestRateLimiter *account2.RequestRateLimiter
	*actionx.Config
	*autil.FormHelper[SSOSignInCmdData]
}

func NewSSOSignInCmd(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
	requestRateLimiter *account2.RequestRateLimiter,
) *SSOSignInCmd {
	config := actionx.NewConfig(actions.Route("sso-sign-in-cmd"), false).EnablePublicAccess()
	cmd := &SSOSignInCmd{
		infra:              infra,
		actions:            actions,
		connectionService:  connectionService,
		requestRateLimiter: requestRateLimiter,
		Config:             config,
		FormHelper: autil.NewFormHelperX[SSOSignInCmdData](
			infra,
			config,
			widget.T("Sign in with SSO"),
			widget.T("Continue"),
		),
	}
	if infra.SystemConfig().IsSaaSModeEnabled() {
		cmd.SetDescription(func(*SSOSignInCmdData) *widget.Text {
			return widget.T(SSOPlanText)
		})
	}
	return cmd
}

// SSOPlanText explains eligibility without disclosing the plan of an email address.
const SSOPlanText = "SSO is available on Pro and Unlimited. The free trial does not include SSO."

func (qq *SSOSignInCmd) Data(email string) *SSOSignInCmdData {
	return &SSOSignInCmdData{Email: email}
}

func (qq *SSOSignInCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[SSOSignInCmdData](rw, req, ctx)
	if err != nil {
		return err
	}
	if !qq.requestRateLimiter.Allow(
		rateLimitKey("sso-sign-in-ip", clientKeyFromRequest(req)),
		signInRateLimitWindow,
		signInRateLimitPerIP,
	) {
		return e.NewHTTPErrorf(http.StatusTooManyRequests, "Too many sign-in attempts. Please try again in a minute.")
	}

	organizationID, err := qq.connectionService.OrganizationIDByEmail(
		ctx, ctx.VisitorCtx().MainTx, normalizeEmail(data.Email), qq.infra.SystemConfig().IsSaaSModeEnabled(),
	)
	if err != nil {
		if errors.Is(err, sso.ErrNotConfigured) {
			return e.NewHTTPErrorf(http.StatusBadRequest, "SSO is not set up for this email address. If you are new, use the sign-in page of your organization.")
		}
		return err
	}

	// Authentication transition: the provider's page replaces the application.
	rw.Header().Set("HX-Redirect", route.SSOSignIn(organizationID))
	return nil
}
