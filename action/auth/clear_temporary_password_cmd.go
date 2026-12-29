package auth

import (
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type ClearTemporaryPasswordCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[ClearTemporaryPasswordCmdData]
}

func NewClearTemporaryPasswordCmd(infra *common.Infra, actions *Actions) *ClearTemporaryPasswordCmd {
	config := actionx.NewConfig(actions.Route("clear-temporary-password-cmd"), false)
	return &ClearTemporaryPasswordCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
		FormHelper: autil.NewFormHelperX[ClearTemporaryPasswordCmdData](
			infra,
			config,
			widget.T("Clear temporary password"),
			widget.T("Clear"),
		).SetExtraFields(IdentityConfirmationFields),
	}
}

func (qq *ClearTemporaryPasswordCmd) Data() *ClearTemporaryPasswordCmdData {
	return &ClearTemporaryPasswordCmdData{}
}

func (qq *ClearTemporaryPasswordCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if !ctx.IsMainCtx() {
		return e.NewHTTPErrorf(http.StatusUnauthorized, "You must be signed in to change your password.")
	}

	if _, err := autil.FormData[ClearTemporaryPasswordCmdData](rw, req, ctx); err != nil {
		return err
	}
	if err := ConfirmIdentity(qq.infra, req, ctx.MainCtx()); err != nil {
		return err
	}

	accountx := ctx.MainCtx().Account
	accountm := account.NewAccount(accountx)
	accountm.ClearTemporaryPassword(ctx)

	rw.Header().Set("HX-Reswap", "none")
	rw.Header().Set("HX-Trigger", event.TemporaryPasswordCleared.String())

	rw.AddRenderables(widget.NewSnackbarf("Temporary password cleared."))
	return nil
}
