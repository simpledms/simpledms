package auth

import (
	"fmt"
	"net/http"
	"strings"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

const (
	passkeyRecoveryCodesDialogID = "passkeyRecoveryCodesDialog"

	// backupCodesGeneratedEvent makes passkey.js open the dialog with the new backup codes.
	backupCodesGeneratedEvent = "passkeyRecoveryCodesGenerated"
)

type PasskeyRecoveryCodesDialog struct {
	infra   *common.Infra
	actions *Actions
	store   *account2.PasskeyRecoveryCodesStore
	*actionx.Config
}

func NewPasskeyRecoveryCodesDialog(
	infra *common.Infra,
	actions *Actions,
	store *account2.PasskeyRecoveryCodesStore,
) *PasskeyRecoveryCodesDialog {
	config := actionx.NewConfig(actions.Route("passkey-recovery-codes-dialog"), true).EnableSetupSessionAccess()
	return &PasskeyRecoveryCodesDialog{
		infra:   infra,
		actions: actions,
		store:   store,
		Config:  config,
	}
}

func (qq *PasskeyRecoveryCodesDialog) Data(token string) *PasskeyRecoveryCodesDialogData {
	return &PasskeyRecoveryCodesDialogData{
		Token: token,
	}
}

func (qq *PasskeyRecoveryCodesDialog) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	_, err := qq.actions.RequireMainCtx(ctx, "You must be signed in to view backup codes.")
	if err != nil {
		return err
	}

	data, err := autil.FormData[PasskeyRecoveryCodesDialogData](rw, req, ctx)
	if err != nil {
		return err
	}

	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("Pragma", "no-cache")

	// One-time-result transport exception: this consumes an in-memory result token
	// from a committed WebAuthn command, not business records or pending uploads.
	recoveryCodes, ok := qq.store.Consume(data.Token)
	if !ok {
		return e.NewHTTPErrorf(http.StatusBadRequest, "The backup codes are no longer available. Please generate a new set.")
	}

	return qq.infra.Renderer().Render(rw, ctx, qq.Widget(recoveryCodes.Text, recoveryCodes.AccountName))
}

func (qq *PasskeyRecoveryCodesDialog) Widget(recoveryCodesText string, accountName string) *widget.Dialog {
	content := &widget.RecoveryCodesDialogContent{
		CodesText:   strings.TrimSpace(recoveryCodesText),
		AccountName: strings.TrimSpace(accountName),
	}

	return &widget.Dialog{
		Widget: widget.Widget[widget.Dialog]{
			ID: passkeyRecoveryCodesDialogID,
		},
		Headline:     widget.T("Passkey backup codes"),
		IsOpenOnLoad: true,
		// the codes are shown only once
		IsClosedByButtonOnly: true,
		FooterActions: []widget.IWidget{
			content.PrintButton(),
			content.CopyButton(),
			content.DownloadButton(),
		},
		Child: content,
	}
}

// backupCodesAccountName is printed with the backup codes. The email is needed to sign in with one.
func backupCodesAccountName(accountx *entmain.Account) string {
	email := accountx.Email.String()
	name := strings.TrimSpace(
		strings.TrimSpace(accountx.FirstName) + " " + strings.TrimSpace(accountx.LastName),
	)
	if name != "" {
		return fmt.Sprintf("%s (%s)", name, email)
	}

	return email
}
