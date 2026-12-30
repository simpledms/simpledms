package auth

import (
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

const passkeyRegisterDialogID = "passkeyRegisterDialog"
const passkeyRegisterDialogContentID = "passkeyRegisterDialogContent"

type PasskeyRegisterDialog struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewPasskeyRegisterDialog(infra *common.Infra, actions *Actions) *PasskeyRegisterDialog {
	config := actionx.NewConfig(actions.Route("passkey-register-dialog"), true).EnableSetupSessionAccess()
	return &PasskeyRegisterDialog{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *PasskeyRegisterDialog) Data() *PasskeyRegisterDialogData {
	return &PasskeyRegisterDialogData{}
}

func (qq *PasskeyRegisterDialog) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	mainCtx, err := qq.actions.RequireMainCtx(ctx, "You must be signed in to register a passkey.")
	if err != nil {
		return err
	}
	var confirmationFields []widget.IWidget
	if !isExemptForPasskeys(mainCtx) {
		confirmationFields, err = identityConfirmationFields(req, mainCtx, true)
		if err != nil {
			return err
		}
	}

	hasBackupCodes := len(mainCtx.Account.PasskeyRecoveryCodeHashes) > 0
	return qq.infra.Renderer().Render(rw, ctx, qq.widget(confirmationFields, hasBackupCodes))
}

func (qq *PasskeyRegisterDialog) widget(
	confirmationFields []widget.IWidget, hasBackupCodes bool,
) *widget.Dialog {
	content := &widget.PasskeyRegisterDialogContent{
		Widget: widget.Widget[widget.PasskeyRegisterDialogContent]{
			ID: passkeyRegisterDialogContentID,
		},
		DialogID:           passkeyRegisterDialogID,
		ConfirmationFields: confirmationFields,
		HasBackupCodes:     hasBackupCodes,
	}

	return &widget.Dialog{
		Widget: widget.Widget[widget.Dialog]{
			ID: passkeyRegisterDialogID,
		},
		Headline:     widget.T("Register passkey"),
		SubmitLabel:  content.SubmitLabel(),
		FormID:       content.FormID(),
		IsOpenOnLoad: true,
		Child:        content,
	}
}
