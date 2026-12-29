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
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type SetInitialPasswordCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[SetInitialPasswordCmdData]
}

func NewSetInitialPasswordCmd(infra *common.Infra, actions *Actions) *SetInitialPasswordCmd {
	config := actionx.NewConfig(actions.Route("set-initial-password-cmd"), false)
	cmd := &SetInitialPasswordCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
	cmd.FormHelper = autil.NewFormHelperX[SetInitialPasswordCmdData](
		infra,
		config,
		widget.T("Set password"),
		widget.T("Set password"),
	).SetExtraFields(cmd.confirmationFields)
	return cmd
}

func (qq *SetInitialPasswordCmd) Data(newPassword, confirmPassword string) *SetInitialPasswordCmdData {
	return &SetInitialPasswordCmdData{
		NewPassword:     newPassword,
		ConfirmPassword: confirmPassword,
	}
}

func (qq *SetInitialPasswordCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	// Ensure user is logged in
	if !ctx.IsMainCtx() {
		return e.NewHTTPErrorf(http.StatusUnauthorized, "You must be signed in to change your password.")
	}

	data, err := autil.FormData[SetInitialPasswordCmdData](rw, req, ctx)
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
	needsConfirmation, err := qq.needsConfirmation(req, ctx.MainCtx())
	if err != nil {
		return err
	}
	if needsConfirmation {
		if err := ConfirmIdentity(qq.infra, req, ctx.MainCtx()); err != nil {
			return err
		}
	}
	sessionValue, err := currentSessionValue(req)
	if err != nil {
		return err
	}

	err = accountm.SetInitialPassword(ctx, data.NewPassword, data.ConfirmPassword, sessionValue)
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
	rw.Header().Set("HX-Trigger", event.InitialPasswordSet.String())

	rw.AddRenderables(widget.NewSnackbarf("Password set."))
	return nil
}

func (qq *SetInitialPasswordCmd) confirmationFields(
	req *httpx.Request,
	ctx ctxx.Context,
) ([]widget.IWidget, error) {
	if !ctx.IsMainCtx() {
		return nil, newSignInRequiredError()
	}
	needsConfirmation, err := qq.needsConfirmation(req, ctx.MainCtx())
	if err != nil || !needsConfirmation {
		return nil, err
	}
	return IdentityConfirmationFields(req, ctx)
}

// needsConfirmation spares users who have just signed in with the temporary password from typing it
// again. It exempts users who have no proof and could not sign in again, because their temporary
// password expired, SimpleDMS cannot mail them a new one, and they use neither SSO nor a passkey.
func (qq *SetInitialPasswordCmd) needsConfirmation(
	req *httpx.Request,
	ctx *ctxx.MainContext,
) (bool, error) {
	hasProof := ctx.IsSSOSession ||
		ctx.Account.PasskeyLoginEnabled ||
		account.NewAccount(ctx.Account).HasTemporaryPassword()
	if !hasProof {
		if !qq.infra.SystemConfig().CanSendMails() {
			return false, nil
		}
		return false, ensureRecentSignIn(req, ctx)
	}
	isRecent, err := isRecentSignIn(req, ctx)
	return !isRecent, err
}
