package auth

import (
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/mailer"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type ChangePasswordCmd struct {
	infra              *common.Infra
	actions            *Actions
	requestRateLimiter *account.RequestRateLimiter
	*actionx.Config
	*autil.FormHelper[ChangePasswordCmdData]
}

func NewChangePasswordCmd(
	infra *common.Infra,
	actions *Actions,
	requestRateLimiter *account.RequestRateLimiter,
) *ChangePasswordCmd {
	config := actionx.NewConfig(actions.Route("change-password-cmd"), false)
	return &ChangePasswordCmd{
		infra:              infra,
		actions:            actions,
		requestRateLimiter: requestRateLimiter,
		Config:             config,
		FormHelper: autil.NewFormHelperX[ChangePasswordCmdData](
			infra,
			config,
			widget.T("Change password"),
			widget.T("Change"),
		),
	}
}

func (qq *ChangePasswordCmd) Data(currentPassword, newPassword, confirmPassword string) *ChangePasswordCmdData {
	return &ChangePasswordCmdData{
		CurrentOrTemporaryPassword: currentPassword,
		NewPassword:                newPassword,
		ConfirmPassword:            confirmPassword,
	}
}

func (qq *ChangePasswordCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	// Ensure user is logged in
	if !ctx.IsMainCtx() {
		return e.NewHTTPErrorf(http.StatusUnauthorized, "You must be signed in to change your password.")
	}

	data, err := autil.FormData[ChangePasswordCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	accountx := ctx.MainCtx().Account
	accountm := account.NewAccount(accountx)

	err = ensureSignInMethodAllowed(
		ctx,
		accountx,
		SignInMethodPassword,
		qq.infra.SystemConfig().IsSaaSModeEnabled(),
	)
	if err != nil {
		return err
	}
	sessionValue, err := currentSessionValue(req)
	if err != nil {
		return err
	}
	// Whoever takes over a session must not be able to try out passwords. A limit for the account
	// would also keep the owner from changing the password.
	if !qq.requestRateLimiter.Allow(
		rateLimitKey("change-password", sessionmodel.HashValue(sessionValue)),
		signInRateLimitWindow,
		changePasswordRateLimit,
	) {
		return e.NewHTTPErrorf(
			http.StatusTooManyRequests,
			"Too many attempts. Please try again in a minute.",
		)
	}

	err = accountm.ChangePassword(
		ctx,
		data.CurrentOrTemporaryPassword,
		data.NewPassword,
		data.ConfirmPassword,
		sessionValue,
	)
	if err != nil {
		log.Println(err)
		return err
	}
	mailer.NewMailer().SignInMethodChanged(
		ctx,
		accountx,
		widget.T("The password of your account was changed."),
	)

	rw.Header().Set("HX-Reswap", "none")
	rw.Header().Set("HX-Trigger", event.PasswordChanged.String())

	rw.AddRenderables(widget.NewSnackbarf("Password changed."))
	return nil
}
