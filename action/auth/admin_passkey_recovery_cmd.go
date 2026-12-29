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
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type AdminPasskeyRecoveryCmd struct {
	infra          *common.Infra
	actions        *Actions
	passkeyService *account2.PasskeyService
	store          *account2.PasskeyRecoveryCodesStore
	*actionx.Config
	*autil.FormHelper[AdminPasskeyRecoveryCmdData]
}

func NewAdminPasskeyRecoveryCmd(
	infra *common.Infra,
	actions *Actions,
	passkeyService *account2.PasskeyService,
	store *account2.PasskeyRecoveryCodesStore,
) *AdminPasskeyRecoveryCmd {
	config := actionx.NewConfig(actions.Route("admin-passkey-recovery-cmd"), false)
	return &AdminPasskeyRecoveryCmd{
		infra:          infra,
		actions:        actions,
		passkeyService: passkeyService,
		store:          store,
		Config:         config,
		FormHelper: autil.NewFormHelperX[AdminPasskeyRecoveryCmdData](
			infra,
			config,
			widget.T("Create backup codes for a user"),
			widget.T("Create"),
		).SetDescription(func(*AdminPasskeyRecoveryCmdData) *widget.Text {
			return widget.T("The user is signed out on all devices, and the previous backup codes stop working.")
		}).SetExtraFields(IdentityConfirmationFields),
	}
}

func (qq *AdminPasskeyRecoveryCmd) Data(email string) *AdminPasskeyRecoveryCmdData {
	return &AdminPasskeyRecoveryCmdData{
		Email: email,
	}
}

func (qq *AdminPasskeyRecoveryCmd) FormHandler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if _, err := qq.requireSupporter(ctx); err != nil {
		return err
	}
	return qq.FormHelper.FormHandler(rw, req, ctx)
}

func (qq *AdminPasskeyRecoveryCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	mainCtx, err := qq.requireSupporter(ctx)
	if err != nil {
		return err
	}

	data, err := autil.FormData[AdminPasskeyRecoveryCmdData](rw, req, mainCtx)
	if err != nil {
		return err
	}
	// The codes sign in as the target, which can be another admin.
	if err := ConfirmIdentity(qq.infra, req, mainCtx); err != nil {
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

	recoveryCodesToken := qq.store.Store(backupCodesAccountName(targetAccountx), recoveryCodes)
	rw.Header().Set("HX-Trigger", string(util.JSON(map[string]any{
		backupCodesGeneratedEvent: map[string]string{"recoveryCodesToken": recoveryCodesToken},
	})))
	return writeJSONResponse(rw, struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}{
		RecoveryCodes: recoveryCodes,
	})
}

func (qq *AdminPasskeyRecoveryCmd) requireSupporter(ctx ctxx.Context) (*ctxx.MainContext, error) {
	mainCtx, err := qq.actions.RequireMainCtx(ctx, "You must be signed in to perform this action.")
	if err != nil {
		return nil, err
	}
	err = qq.actions.RequireMainRole(
		mainCtx,
		"Only admins and supporters can run assisted passkey recovery.",
		mainrole.Admin,
		mainrole.Supporter,
	)
	if err != nil {
		return nil, err
	}
	return mainCtx, nil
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
