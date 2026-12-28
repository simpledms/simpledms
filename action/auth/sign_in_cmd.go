package auth

import (
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entx"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type SignInCmd struct {
	infra              *common.Infra
	actions            *Actions
	requestRateLimiter *account2.RequestRateLimiter
	*actionx.Config
	*autil.FormHelper[SignInCmdData]
}

func NewSignInCmd(
	infra *common.Infra,
	actions *Actions,
	requestRateLimiter *account2.RequestRateLimiter,
) *SignInCmd {
	config := actionx.NewConfig(
		actions.Route("sign-in-cmd"),
		false,
	).EnablePublicAccess()
	return &SignInCmd{
		infra:              infra,
		actions:            actions,
		requestRateLimiter: requestRateLimiter,
		Config:             config,
		FormHelper: autil.NewFormHelperX[SignInCmdData](
			infra,
			config,
			widget.T("Sign in"),
			widget.T("Sign in"),
		),
	}
}

func (qq *SignInCmd) Data(email, password string) *SignInCmdData {
	return &SignInCmdData{
		Email:    email,
		Password: password,
	}
}

func (qq *SignInCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[SignInCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	if !qq.requestRateLimiter.Allow(
		rateLimitKey("sign-in-ip", clientKeyFromRequest(req)),
		signInRateLimitWindow,
		signInRateLimitPerIP,
	) {
		return e.NewHTTPErrorf(http.StatusTooManyRequests, "Too many sign-in attempts. Please try again in a minute.")
	}

	// not perfect, a real user can be locked out...
	if !qq.requestRateLimiter.Allow(
		rateLimitKey("sign-in-email", normalizeRateLimitedEmail(data.Email)),
		signInRateLimitWindow,
		signInRateLimitPerEmail,
	) {
		return e.NewHTTPErrorf(http.StatusTooManyRequests, "Too many sign-in attempts. Please try again in a minute.")
	}

	// not checked if tenant is already initialized because tenant is independent of user;
	// user can belong to multiple tenants

	accountx, err := ctx.VisitorCtx().MainTx.Account.Query().Where(account.Email(entx.NewCIText(data.Email))).Only(ctx)
	if err != nil {
		if entmain.IsNotFound(err) {
			return qq.refuseUnknownAccount(rw, ctx, data)
		}
		log.Println(err)
		return err
	}
	accountm := account2.NewAccount(accountx)
	passkeyPolicy, err := accountm.PasskeyPolicy(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	isTenantPasskeyEnrollmentRequired := passkeyPolicy.IsTenantPasskeyEnrollmentRequired()

	isSaaSModeEnabled := qq.infra.SystemConfig().IsSaaSModeEnabled()
	if passkeyPolicy.IsPasswordSignInAllowed() {
		// Checked before the password, so that the answer does not tell whether a password is
		// correct that the account cannot use. Accounts with a passkey get that hint below.
		err = ensureSignInMethodAllowed(ctx, accountx, SignInMethodPassword, isSaaSModeEnabled)
		if err != nil {
			log.Println(err)
			return err
		}
	}

	isValid, err := accountm.AuthWithPasskeyPolicy(ctx, data.Password, passkeyPolicy)
	if !isValid {
		rw.AddRenderables(widget.NewSnackbarf("Invalid credentials. Please try again."))
		return err
	}

	err = createAccountSession(
		rw,
		req,
		ctx,
		accountx,
		SignInMethodPassword,
		data.TemporarySession || isTenantPasskeyEnrollmentRequired,
		isSaaSModeEnabled,
		qq.infra.SystemConfig().AllowInsecureCookies(),
	)
	if err != nil {
		log.Println(err)
		return err
	}

	if isTenantPasskeyEnrollmentRequired {
		rw.AddRenderables(widget.NewSnackbarf("Passkey setup is required by your organization. Register a passkey now."))
	} else {
		rw.AddRenderables(widget.NewSnackbarf("Signed in."))
	}

	// Authentication transition: reload with the newly committed Session cookie.
	rw.Header().Set("HX-Redirect", route.Dashboard())

	return nil
}

// refuseUnknownAccount answers like an existing account does to a wrong password, with the same
// limit and after the same time. Otherwise the form would tell which emails have an account.
func (qq *SignInCmd) refuseUnknownAccount(
	rw httpx.ResponseWriter,
	ctx ctxx.Context,
	data *SignInCmdData,
) error {
	if !qq.requestRateLimiter.Allow(
		rateLimitKey("sign-in-unknown-email", normalizeRateLimitedEmail(data.Email)),
		unknownEmailRateLimitWindow,
		unknownEmailRateLimit,
	) {
		return e.NewHTTPErrorf(
			http.StatusUnauthorized,
			"Too many sign-in attempts. Please try again in 10 seconds.",
		)
	}

	_, err := account2.NewAccount(&entmain.Account{}).IsAnyPasswordValid(ctx, data.Password)
	if err != nil {
		return err
	}
	rw.AddRenderables(widget.NewSnackbarf("Invalid credentials. Please try again."))
	return nil
}
