package admin

import (
	"log"
	"net/http"

	"github.com/simpledms/simpledms/action/auth"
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

type ChangePassphraseCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[ChangePassphraseCmdData]
}

func NewChangePassphraseCmd(infra *common.Infra, actions *Actions) *ChangePassphraseCmd {
	config := actionx.NewConfig(actions.Route("change-passphrase-cmd"), false)
	return &ChangePassphraseCmd{
		infra:      infra,
		actions:    actions,
		Config:     config,
		FormHelper: autil.NewFormHelper[ChangePassphraseCmdData](infra, config, widget.T("Change passphrase")),
	}
}

func (qq *ChangePassphraseCmd) Data() *ChangePassphraseCmdData {
	return &ChangePassphraseCmdData{}
}

// FormHandler asks for the current passphrase only if there is one.
func (qq *ChangePassphraseCmd) FormHandler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	// the form tells whether a passphrase is set
	if err := qq.requireAdmin(ctx); err != nil {
		return err
	}

	if err := qq.ensureRecentSignIn(req, ctx); err != nil {
		return err
	}

	title := widget.T("Set passphrase")
	var fields widget.IWidget = widget.NewFormFields(ctx, &SetPassphraseFormData{})
	if qq.infra.SystemConfig().IsIdentityEncryptedWithPassphrase() {
		title = widget.T("Change passphrase")
		fields = widget.NewFormFields(ctx, qq.Data())
	}

	form := &widget.Form{
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.Endpoint(),
			HxSwap: "none",
		},
		Children: []widget.IWidget{
			widget.Tf(
				"After every restart, the app stays locked until someone enters the passphrase at %s. Without the passphrase, all files are lost.",
				qq.infra.SystemConfig().AbsoluteURL("/?unlock"),
			).SetWrap(),
			fields,
		},
	}
	return qq.infra.Renderer().Render(rw, ctx, autil.WrapWidget(
		title,
		title,
		form,
		actionx.ResponseWrapper(req.URL.Query().Get("wrapper")),
		widget.DialogLayoutDefault,
	))
}

func (qq *ChangePassphraseCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if err := qq.requireAdmin(ctx); err != nil {
		return err
	}

	if err := qq.ensureRecentSignIn(req, ctx); err != nil {
		return err
	}

	data, err := autil.FormData[ChangePassphraseCmdData](rw, req, ctx)
	if err != nil {
		return err
	}

	hadPassphrase := qq.infra.SystemConfig().IsIdentityEncryptedWithPassphrase()
	err = qq.infra.SystemConfig().ChangePassphrase(
		ctx,
		data.CurrentPassphrase,
		data.NewPassphrase,
		data.ConfirmNewPassphrase,
	)
	if err != nil {
		log.Println(err)
		return err
	}

	rw.Header().Set("HX-Trigger", event.AppPassphraseChanged.String())
	if hadPassphrase {
		rw.AddRenderables(widget.NewSnackbarf("Passphrase changed."))
		return nil
	}
	rw.AddRenderables(widget.NewSnackbarf("Passphrase set."))

	return nil
}

// ensureRecentSignIn keeps somebody with a stolen session from setting the first passphrase. Later,
// the current one protects it.
func (qq *ChangePassphraseCmd) ensureRecentSignIn(req *httpx.Request, ctx ctxx.Context) error {
	if qq.infra.SystemConfig().IsIdentityEncryptedWithPassphrase() {
		return nil
	}
	return auth.EnsureRecentSignIn(req, ctx.MainCtx())
}

func (qq *ChangePassphraseCmd) requireAdmin(ctx ctxx.Context) error {
	if !ctx.IsMainCtx() {
		return e.NewHTTPErrorf(http.StatusUnauthorized, "You must be signed in to change the passphrase.")
	}
	if ctx.MainCtx().Account.Role != mainrole.Admin {
		return e.NewHTTPErrorf(http.StatusForbidden, "You must be an admin to change the passphrase.")
	}
	return nil
}
