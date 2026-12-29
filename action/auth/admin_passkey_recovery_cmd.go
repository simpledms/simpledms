package auth

import (
	"errors"
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/mailer"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type AdminPasskeyRecoveryCmd struct {
	infra          *common.Infra
	actions        *Actions
	passkeyService *account2.PasskeyService
	*actionx.Config
}

func NewAdminPasskeyRecoveryCmd(
	infra *common.Infra,
	actions *Actions,
	passkeyService *account2.PasskeyService,
) *AdminPasskeyRecoveryCmd {
	config := actionx.NewConfig(actions.Route("admin-passkey-recovery-cmd"), false)
	return &AdminPasskeyRecoveryCmd{
		infra:          infra,
		actions:        actions,
		passkeyService: passkeyService,
		Config:         config,
	}
}

func (qq *AdminPasskeyRecoveryCmd) Data(email string) *AdminPasskeyRecoveryCmdData {
	return &AdminPasskeyRecoveryCmdData{
		Email: email,
	}
}

func (qq *AdminPasskeyRecoveryCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	mainCtx, err := qq.actions.RequireMainCtx(ctx, "You must be signed in to perform this action.")
	if err != nil {
		return err
	}

	err = qq.actions.RequireMainRole(
		mainCtx,
		"Only admins and supporters can run assisted passkey recovery.",
		mainrole.Admin,
		mainrole.Supporter,
	)
	if err != nil {
		return err
	}

	// Admins can create backup codes for their own account, too.
	if err := EnsureRecentSignIn(req, mainCtx); err != nil {
		return err
	}

	data, err := autil.FormData[AdminPasskeyRecoveryCmdData](rw, req, mainCtx)
	if err != nil {
		return err
	}

	targetAccountx, recoveryCodes, err := qq.passkeyService.AssistedRecoveryCodesForEmail(mainCtx, normalizeEmail(data.Email), 10)
	if err != nil {
		return err
	}
	if err := qq.ensureBackupCodesWork(mainCtx, targetAccountx); err != nil {
		return err
	}

	err = account2.NewAccount(targetAccountx).InvalidateSessions(mainCtx)
	if err != nil {
		log.Println(err)
		return err
	}
	mailer.NewMailer().SignInMethodChanged(
		mainCtx,
		targetAccountx,
		widget.T("New backup codes were created for your account. The previous ones no longer work."),
	)

	log.Printf(
		"admin assisted passkey recovery actor_account_id=%d target_account_id=%d",
		mainCtx.Account.ID,
		targetAccountx.ID,
	)

	return writeJSONResponse(rw, struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}{
		RecoveryCodes: recoveryCodes,
	})
}

// ensureBackupCodesWork keeps the user from being signed out for backup codes that the sign-in
// refuses.
func (qq *AdminPasskeyRecoveryCmd) ensureBackupCodesWork(
	ctx *ctxx.MainContext,
	targetAccountx *entmain.Account,
) error {
	isSaaSModeEnabled := qq.infra.SystemConfig().IsSaaSModeEnabled()
	err := ensureSignInMethodAllowed(ctx, targetAccountx, SignInMethodBackupCode, isSaaSModeEnabled)
	if err == nil {
		err = ensureActiveOrganizationForSignIn(ctx, targetAccountx, isSaaSModeEnabled)
	}
	if httpErr, ok := errors.AsType[*e.HTTPError](err); ok && httpErr.StatusCode() == http.StatusForbidden {
		return e.NewHTTPErrorf(
			http.StatusConflict,
			"Backup codes would not work for this account. It can only sign in with SSO, or its organization was deleted.",
		)
	}
	return err
}
