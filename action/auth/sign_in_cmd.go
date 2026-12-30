package auth

import (
	"log"
	"net/http"
	"strconv"
	"time"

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
	return autil.RunPrepared(qq, rw, req, ctx)
}

func (qq *SignInCmd) PrepareWrite(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) (autil.PreparedWrite, error) {
	data, err := autil.FormData[SignInCmdData](rw, req, ctx)
	if err != nil {
		return nil, err
	}
	data.Email = normalizeEmail(data.Email)

	if !qq.requestRateLimiter.Allow(
		rateLimitKey("sign-in-ip", clientKeyFromRequest(req)),
		signInRateLimitWindow,
		signInRateLimitPerIP,
	) {
		return nil, e.NewHTTPErrorf(http.StatusTooManyRequests, "Too many sign-in attempts. Please try again in a minute.")
	}

	lookup := func(ctx ctxx.Context) (*entmain.Account, error) {
		return ctx.VisitorCtx().MainTx.Account.Query().Where(account.Email(entx.NewCIText(data.Email))).Only(ctx)
	}
	snapshot, err := lookup(ctx)
	if entmain.IsNotFound(err) {
		snapshot = &entmain.Account{}
	} else if err != nil {
		return nil, err
	}
	// A policy refusal is not a password attempt. Check again in the write
	// transaction because the organization can change policy while hashing.
	key := rateLimitKey("sign-in-email", data.Email)
	if snapshot.ID != 0 {
		// Reusing an address after deletion creates a different account.
		key = rateLimitKey("sign-in-account", strconv.FormatInt(snapshot.ID, 10))
		policy, err := account2.NewAccount(snapshot).PasskeyPolicy(ctx)
		if err != nil {
			return nil, err
		}
		if !policy.IsPasswordSignInAllowed() {
			// The account may have a passkey that it can no longer use.
			if err := ensureSignInMethodAllowed(ctx, snapshot, SignInMethodPasskey, qq.infra.SystemConfig().IsSaaSModeEnabled()); err != nil {
				return nil, err
			}
			return nil, e.NewHTTPErrorf(http.StatusUnauthorized, "Passkey sign-in is required for this account.")
		}
		if err := ensureSignInMethodAllowed(ctx, snapshot, SignInMethodPassword, qq.infra.SystemConfig().IsSaaSModeEnabled()); err != nil {
			return nil, err
		}
	}
	startedAt := time.Now()
	if _, ok := qq.requestRateLimiter.AllowAt(startedAt, key, account2.PasswordAttemptWindow, 1); !ok {
		return nil, e.NewHTTPErrorf(http.StatusUnauthorized, "Too many sign-in attempts. Please try again in 10 seconds.")
	}
	attempt := account2.NewAccount(snapshot).PreparePasswordAttempt(data.Password, startedAt)
	return func(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
		accountx, err := lookup(ctx)
		if entmain.IsNotFound(err) || (err == nil && accountx.ID != snapshot.ID) {
			rw.AddRenderables(widget.NewSnackbarf("Invalid credentials. Please try again.").SetIsError(true))
			return nil
		}
		if err != nil {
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

		isValid, err := accountm.AuthWithPasskeyPolicy(ctx, attempt, passkeyPolicy)
		if !isValid {
			rw.AddRenderables(widget.NewSnackbarf("Invalid credentials. Please try again.").SetIsError(true))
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
	}, nil
}
