package auth

import (
	"errors"
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/mailer"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type ChangePasswordCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[ChangePasswordCmdData]
}

func NewChangePasswordCmd(infra *common.Infra, actions *Actions) *ChangePasswordCmd {
	config := actionx.NewConfig(actions.Route("change-password-cmd"), false)
	return &ChangePasswordCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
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
	forgetAttempts, err := limitIdentityAttempts(qq.infra, req)
	if err != nil {
		return err
	}

	err = accountm.ChangePassword(
		ctx,
		data.CurrentOrTemporaryPassword,
		data.NewPassword,
		data.ConfirmPassword,
		sessionValue,
	)
	if errors.Is(err, account.ErrWrongCurrentPassword) {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Current password is invalid.")
	}
	// A mistake in the new password is not an attempt to guess the current one.
	forgetAttempts()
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
