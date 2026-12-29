package auth

import (
	"log"
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	account2 "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type ClearPasskeysCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewClearPasskeysCmd(infra *common.Infra, actions *Actions) *ClearPasskeysCmd {
	config := actionx.NewConfig(actions.Route("clear-passkeys-cmd"), false)
	return &ClearPasskeysCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *ClearPasskeysCmd) Data() *ClearPasskeysCmdData {
	return &ClearPasskeysCmdData{}
}

func (qq *ClearPasskeysCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	mainCtx, err := qq.actions.RequireMainCtx(ctx, "You must be signed in to manage passkeys.")
	if err != nil {
		return err
	}

	accountm := account2.NewAccount(mainCtx.Account)
	isTenantPolicyEnforced, err := accountm.IsTenantPasskeyAuthEnforced(mainCtx)
	if err != nil {
		log.Println(err)
		return err
	}
	requirement, err := sso.NewConnectionService().Requirement(mainCtx, mainCtx.MainTx, mainCtx.Account.ID)
	if err != nil {
		return err
	}
	if requirement.IsSSORequired && requirement.IsOwner {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Your organization requires SSO, so owners must keep a passkey in case the identity provider fails.",
		)
	}
	if isTenantPolicyEnforced {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Passkeys cannot be removed because an organization requires passkey sign-in.")
	}

	if _, err := autil.FormData[ClearPasskeysCmdData](rw, req, mainCtx); err != nil {
		return err
	}
	if err := ConfirmIdentity(qq.infra, req, mainCtx); err != nil {
		return err
	}

	err = accountm.ClearPasskeys(mainCtx)
	if err != nil {
		return err
	}

	err = finishSignInMethodChange(
		req,
		mainCtx,
		wx.T("All passkeys were deleted from your account."),
	)
	if err != nil {
		return err
	}

	rw.AddRenderables(wx.NewSnackbarf("All passkeys were removed."))
	rw.Header().Set("HX-Trigger", event.AccountUpdated.String())

	log.Printf("passkeys cleared account_id=%d", mainCtx.Account.ID)

	return nil
}
