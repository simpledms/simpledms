package auth

import (
	"log"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type RegeneratePasskeyCodesCmd struct {
	infra          *common.Infra
	actions        *Actions
	passkeyService *account2.PasskeyService
	store          *account2.PasskeyRecoveryCodesStore
	*actionx.Config
	*autil.FormHelper[RegeneratePasskeyCodesCmdData]
}

func NewRegeneratePasskeyCodesCmd(
	infra *common.Infra,
	actions *Actions,
	passkeyService *account2.PasskeyService,
	store *account2.PasskeyRecoveryCodesStore,
) *RegeneratePasskeyCodesCmd {
	config := actionx.NewConfig(actions.Route("regenerate-passkey-codes-cmd"), false).EnableSetupSessionAccess()
	return &RegeneratePasskeyCodesCmd{
		infra:          infra,
		actions:        actions,
		passkeyService: passkeyService,
		store:          store,
		Config:         config,
		FormHelper: autil.NewFormHelperX[RegeneratePasskeyCodesCmdData](
			infra,
			config,
			widget.T("Regenerate backup codes"),
			widget.T("Regenerate"),
		).SetDescription(func(*RegeneratePasskeyCodesCmdData) *widget.Text {
			return widget.T("Regenerate backup codes? Existing codes will stop working.")
		}).SetExtraFields(func(req *httpx.Request, ctx ctxx.Context) ([]widget.IWidget, error) {
			if ctx.IsMainCtx() && isExemptForPasskeys(ctx.MainCtx()) {
				return nil, nil
			}
			return IdentityConfirmationFields(req, ctx)
		}),
	}
}

func (qq *RegeneratePasskeyCodesCmd) Data() *RegeneratePasskeyCodesCmdData {
	return &RegeneratePasskeyCodesCmdData{}
}

func (qq *RegeneratePasskeyCodesCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	mainCtx, err := qq.actions.RequireMainCtx(ctx, "You must be signed in to manage backup codes.")
	if err != nil {
		return err
	}

	err = ensureSignInMethodAllowed(
		mainCtx,
		mainCtx.Account,
		SignInMethodBackupCode,
		qq.infra.SystemConfig().IsSaaSModeEnabled(),
	)
	if err != nil {
		return err
	}
	if _, err := autil.FormData[RegeneratePasskeyCodesCmdData](rw, req, mainCtx); err != nil {
		return err
	}
	err = confirmIdentityForPasskeys(
		qq.infra, req, mainCtx, req.PostFormValue(IdentityConfirmationFieldName), false,
	)
	if err != nil {
		return err
	}

	recoveryCodes, err := qq.passkeyService.RegenerateRecoveryCodes(mainCtx, mainCtx.Account, 10)
	if err != nil {
		return err
	}

	err = finishSignInMethodChange(
		req,
		mainCtx,
		widget.T("New backup codes were created for your account. The previous ones no longer work."),
	)
	if err != nil {
		return err
	}

	log.Printf("passkey backup codes regenerated account_id=%d", mainCtx.Account.ID)

	recoveryCodesToken := qq.store.Store(backupCodesAccountName(mainCtx.Account), recoveryCodes)
	rw.Header().Set("HX-Trigger", string(util.JSON(map[string]any{
		event.AccountUpdated.String(): true,
		backupCodesGeneratedEvent:     map[string]string{"recoveryCodesToken": recoveryCodesToken},
	})))

	return writeJSONResponse(rw, struct {
		RecoveryCodesToken string `json:"recoveryCodesToken"`
	}{
		RecoveryCodesToken: recoveryCodesToken,
	})
}
