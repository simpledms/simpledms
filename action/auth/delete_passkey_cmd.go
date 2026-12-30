package auth

import (
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain/passkeycredential"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type DeletePasskeyCmd struct {
	infra          *common.Infra
	actions        *Actions
	passkeyService *account2.PasskeyService
	*actionx.Config
	*autil.FormHelper[DeletePasskeyCmdData]
}

func NewDeletePasskeyCmd(
	infra *common.Infra,
	actions *Actions,
	passkeyService *account2.PasskeyService,
) *DeletePasskeyCmd {
	config := actionx.NewConfig(actions.Route("delete-passkey-cmd"), false)
	return &DeletePasskeyCmd{
		infra:          infra,
		actions:        actions,
		passkeyService: passkeyService,
		Config:         config,
		FormHelper: autil.NewFormHelperX[DeletePasskeyCmdData](
			infra,
			config,
			wx.T("Delete passkey"),
			wx.T("Delete"),
		).SetDescription(func(data *DeletePasskeyCmdData) *wx.Text {
			if data.IsLastPasskey {
				return wx.Tf(
					"Delete the passkey «%s»? It is your last one. You sign in with a password afterwards, "+
						"and your backup codes stop working.",
					data.PasskeyName,
				)
			}
			return wx.Tf("Delete the passkey «%s»?", data.PasskeyName)
		}).SetExtraFields(IdentityConfirmationFields),
	}
}

func (qq *DeletePasskeyCmd) Data(
	passkeyID, passkeyName string, isLastPasskey bool,
) *DeletePasskeyCmdData {
	return &DeletePasskeyCmdData{
		PasskeyID:     passkeyID,
		PasskeyName:   passkeyName,
		IsLastPasskey: isLastPasskey,
	}
}

func (qq *DeletePasskeyCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	mainCtx, err := qq.actions.RequireMainCtx(ctx, "You must be signed in to manage passkeys.")
	if err != nil {
		return err
	}

	data, err := autil.FormData[DeletePasskeyCmdData](rw, req, mainCtx)
	if err != nil {
		return err
	}

	credentialx, err := qq.passkeyService.OwnCredentialByPublicID(mainCtx, mainCtx.Account.ID, data.PasskeyID)
	if err != nil {
		return err
	}

	accountm := account2.NewAccount(mainCtx.Account)
	isTenantPasskeyRequired, err := accountm.IsTenantPasskeyAuthEnforced(mainCtx)
	if err != nil {
		log.Println(err)
		return err
	}

	passkeyCount := mainCtx.MainTx.PasskeyCredential.Query().
		Where(passkeycredential.AccountID(mainCtx.Account.ID)).
		CountX(mainCtx)
	requirement, err := sso.NewConnectionService().Requirement(mainCtx, mainCtx.MainTx, mainCtx.Account.ID)
	if err != nil {
		return err
	}
	if requirement.IsSSORequired && requirement.IsOwner && passkeyCount <= 1 {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Your organization requires SSO, so owners must keep a passkey in case the identity provider fails.",
		)
	}
	if isTenantPasskeyRequired && passkeyCount <= 1 {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"An organization requires passkey sign-in, so at least one passkey must remain.",
		)
	}

	if err := ConfirmIdentity(qq.infra, req, mainCtx); err != nil {
		return err
	}

	mainCtx.MainTx.PasskeyCredential.DeleteOneID(credentialx.ID).ExecX(mainCtx)

	_, err = accountm.DisablePasskeyLoginAndClearRecoveryCodesIfNoCredentials(mainCtx)
	if err != nil {
		return err
	}

	err = finishSignInMethodChange(req, mainCtx, wx.T("A passkey was deleted from your account."))
	if err != nil {
		return err
	}

	log.Printf("passkey deleted account_id=%d passkey_id=%s", mainCtx.Account.ID, data.PasskeyID)

	rw.AddRenderables(wx.NewSnackbarf("Passkey deleted."))
	rw.Header().Set("HX-Trigger", event.AccountUpdated.String())

	return nil
}
