package auth

import (
	"errors"
	"log"
	"net/http"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/ctxx"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type SignOutCmd struct {
	infra             *common.Infra
	actions           *Actions
	connectionService *sso.ConnectionService
	*actionx.Config
}

func NewSignOutCmd(
	infra *common.Infra,
	actions *Actions,
	connectionService *sso.ConnectionService,
) *SignOutCmd {
	config := actionx.NewConfig(
		actions.Route("sign-out-cmd"),
		false,
	).EnableSetupSessionAccess()
	return &SignOutCmd{
		infra:             infra,
		actions:           actions,
		connectionService: connectionService,
		Config:            config,
	}
}

func (qq *SignOutCmd) Data() *SignOutCmdData {
	return &SignOutCmdData{}
}

func (qq *SignOutCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	cookie, err := req.Cookie(cookiex.SessionCookieName())
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusBadRequest, "Invalid session cookie.")
	}

	cookiex.InvalidateSessionCookie(rw, qq.infra.SystemConfig().AllowInsecureCookies())
	err = sessionmodel.NewSessionService().DeleteByValue(ctx, cookie.Value)
	if err != nil {
		return err
	}

	signInPath, err := qq.signInPath(ctx)
	if err != nil {
		return err
	}
	// Authentication transition: leave authenticated content after revoking the Session.
	rw.Header().Set("HX-Redirect", signInPath)
	return nil
}

// signInPath returns the page on which the user can sign in the same way again.
func (qq *SignOutCmd) signInPath(ctx ctxx.Context) (string, error) {
	if !ctx.VisitorCtx().IsSSOSession {
		return "/", nil
	}
	organizationID, err := qq.connectionService.OrganizationIDByAccount(
		ctx,
		ctx.MainCtx().MainTx,
		ctx.MainCtx().Account.ID,
		qq.infra.SystemConfig().IsSaaSModeEnabled(),
	)
	if errors.Is(err, sso.ErrNotConfigured) {
		return "/", nil
	}
	if err != nil {
		return "", err
	}
	return route.OrganizationSignInPage(organizationID), nil
}
