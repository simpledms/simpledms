package admin

import (
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type RemovePassphraseCmdData struct {
	CurrentPassphrase string `validate:"required" form_attr_type:"password"`
}

type RemovePassphraseCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[RemovePassphraseCmdData]
}

func NewRemovePassphraseCmd(infra *common.Infra, actions *Actions) *RemovePassphraseCmd {
	config := actionx.NewConfig(actions.Route("remove-passphrase-cmd"), false)
	return &RemovePassphraseCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
		FormHelper: autil.NewFormHelperX[RemovePassphraseCmdData](
			infra,
			config,
			widget.T("Remove passphrase"),
			widget.T("Remove"),
		),
	}
}

func (qq *RemovePassphraseCmd) Data() *RemovePassphraseCmdData {
	return &RemovePassphraseCmdData{}
}

func (qq *RemovePassphraseCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if !ctx.IsMainCtx() {
		return e.NewHTTPErrorf(http.StatusUnauthorized, "You must be signed in to remove the passphrase.")
	}
	if ctx.MainCtx().Account.Role != mainrole.Admin {
		return e.NewHTTPErrorf(http.StatusForbidden, "You must be an admin to remove the passphrase.")
	}

	data, err := autil.FormData[RemovePassphraseCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	err = qq.infra.SystemConfig().RemovePassphrase(
		ctx,
		data.CurrentPassphrase,
	)
	if err != nil {
		log.Println(err)
		return err
	}

	rw.Header().Set("HX-Trigger", event.AppPassphraseChanged.String())
	rw.AddRenderables(widget.NewSnackbarf("Passphrase removed."))

	return nil
}
