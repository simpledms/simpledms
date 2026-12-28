package auth

import (
	"log"
	"net/http"
	"time"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/mailer"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/model/main/sso"
	tenantaccessmodel "github.com/simpledms/simpledms/model/main/tenantaccess"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// recentSignInWindow leaves time to register a passkey after signing in for it. The message of
// EnsureRecentSignIn names it.
const recentSignInWindow = 15 * time.Minute

// CreateSSOSession signs in an account its organization's provider authenticated.
func CreateSSOSession(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	accountx *entmain.Account,
	isSaaSModeEnabled bool,
	allowInsecureCookies bool,
) error {
	return createAccountSession(
		rw,
		req,
		ctx,
		accountx,
		SignInMethodSSO,
		false,
		isSaaSModeEnabled,
		allowInsecureCookies,
	)
}

// createAccountSession is shared by all sign-in methods, so the organization check and the SSO
// requirement apply to every one of them.
func createAccountSession(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	accountx *entmain.Account,
	method SignInMethod,
	isTemporarySession bool,
	isSaaSModeEnabled bool,
	allowInsecureCookies bool,
) error {
	if err := ensureActiveOrganizationForSignIn(ctx, accountx, isSaaSModeEnabled); err != nil {
		return err
	}
	if err := ensureSignInMethodAllowed(ctx, accountx, method, isSaaSModeEnabled); err != nil {
		return err
	}

	isSSOSession := method == SignInMethodSSO
	var cookie *http.Cookie
	var err error
	if isSSOSession {
		cookie, err = cookiex.SetSSOSessionCookie(rw, req, allowInsecureCookies)
	} else {
		cookie, err = cookiex.SetSessionCookie(rw, req, isTemporarySession, allowInsecureCookies)
	}
	if err != nil {
		log.Println(err)
		return err
	}

	deletableAt := cookiex.DeletableAt(cookie)

	create := ctx.VisitorCtx().MainTx.Session.
		Create().
		SetAccountID(accountx.ID).
		SetValue(sessionmodel.HashValue(cookie.Value)).
		SetIsTemporarySession(isTemporarySession).
		SetIsSSOSession(isSSOSession).
		SetDeletableAt(deletableAt).
		SetExpiresAt(cookie.Expires)
	if isSSOSession {
		create.SetSSOCheckDueAt(sso.NextSessionCheckAt())
	}
	if err := create.Exec(ctx); err != nil {
		log.Println(err)
		return err
	}

	return account.NewAccount(accountx).NilableRecordSuccessfulLogin(ctx)
}

// currentSessionValue identifies the session of the request.
func currentSessionValue(req *httpx.Request) (string, error) {
	cookie, err := req.Cookie(cookiex.SessionCookieName())
	if err != nil {
		log.Println(err)
		return "", e.NewHTTPErrorf(http.StatusBadRequest, "Invalid session cookie.")
	}
	return cookie.Value, nil
}

// ensureRecentSignInForPasskeys exempts accounts without backup codes. Whoever lost their passkey
// and used the last code could not sign in again.
func ensureRecentSignInForPasskeys(req *httpx.Request, ctx *ctxx.MainContext) error {
	if ctx.Account.PasskeyLoginEnabled && len(ctx.Account.PasskeyRecoveryCodeHashes) == 0 {
		return nil
	}
	return EnsureRecentSignIn(req, ctx)
}

// ensureRecentSignInToRemoveSignInMethod is for removing a passkey or a temporary password. It applies
// only to accounts that could not get back in, because they have no password and SimpleDMS cannot mail
// them a new one. Where it can, whoever lost their passkey and backup codes needs to remove the passkey.
func ensureRecentSignInToRemoveSignInMethod(
	req *httpx.Request,
	ctx *ctxx.MainContext,
	infra *common.Infra,
) error {
	if account.NewAccount(ctx.Account).HasPassword() || infra.SystemConfig().CanSendMails() {
		return nil
	}
	return ensureRecentSignInForPasskeys(req, ctx)
}

// EnsureRecentSignIn keeps somebody with a stolen session from adding a way to sign in. With a
// passkey, for example, they would sign the owner of the account out and turn the password off.
func EnsureRecentSignIn(req *httpx.Request, ctx *ctxx.MainContext) error {
	sessionValue, err := currentSessionValue(req)
	if err != nil {
		return err
	}
	isRecent, err := ctx.MainTx.Session.Query().
		Where(
			session.Value(sessionmodel.HashValue(sessionValue)),
			session.CreatedAtGT(time.Now().Add(-recentSignInWindow)),
		).
		Exist(ctx)
	if err != nil {
		log.Println(err)
		return err
	}
	if !isRecent {
		return e.NewHTTPErrorf(
			http.StatusForbidden,
			"Please sign out and sign in again. This action needs a sign-in within the last 15 minutes.",
		)
	}
	return nil
}

// finishSignInMethodChange signs out the other sessions, so that a stolen one does not survive the
// change, and mails the owner, who may not have made it.
func finishSignInMethodChange(
	req *httpx.Request,
	ctx *ctxx.MainContext,
	change *widget.Text,
) error {
	sessionValue, err := currentSessionValue(req)
	if err != nil {
		return err
	}
	if err := account.NewAccount(ctx.Account).SignOutOtherSessions(ctx, sessionValue); err != nil {
		return err
	}
	mailer.NewMailer().SignInMethodChanged(ctx, ctx.Account, change)
	return nil
}

// CanUseSSO reports whether the provider of an organization may sign the account in. Admins and
// supporters of the hosted service have access beyond that organization.
func CanUseSSO(accountx *entmain.Account, isSaaSModeEnabled bool) bool {
	return !isSaaSModeEnabled || accountx.Role == mainrole.User
}

// ensureSignInMethodAllowed enforces the SSO requirement for the account. Owners of the
// organization can still use a passkey or backup code, so that they can get in when the provider fails.
func ensureSignInMethodAllowed(
	ctx ctxx.Context,
	accountx *entmain.Account,
	method SignInMethod,
	isSaaSModeEnabled bool,
) error {
	if !CanUseSSO(accountx, isSaaSModeEnabled) {
		if method == SignInMethodSSO {
			log.Printf("sso session refused account_id=%d role=%s", accountx.ID, accountx.Role)
			return sso.ErrAdminNotAllowed
		}
		// The requirement would lock the account out.
		return nil
	}
	if method == SignInMethodSSO {
		return nil
	}
	requirement, err := sso.NewConnectionService().Requirement(ctx, ctx.VisitorCtx().MainTx, accountx.ID)
	if err != nil {
		return err
	}
	if !requirement.IsSSORequired || (requirement.IsOwner && method != SignInMethodPassword) {
		return nil
	}
	return e.NewHTTPErrorf(http.StatusForbidden, "Please sign in with SSO. Your account cannot use a password or passkey.")
}

// ensureActiveOrganizationForSignIn rejects SaaS users whose organizations are all deleted.
// Requests check this again later, but no Session must be created in the first place.
func ensureActiveOrganizationForSignIn(
	ctx ctxx.Context,
	accountx *entmain.Account,
	isSaaSModeEnabled bool,
) error {
	if !isSaaSModeEnabled || accountx.Role != mainrole.User {
		return nil
	}

	hasActiveTenantAssignment, err := tenantaccessmodel.NewTenantAccessService().HasActiveTenantAssignment(
		ctx,
		ctx.VisitorCtx().MainTx,
		accountx.ID,
	)
	if err != nil {
		log.Println(err)
		return e.NewHTTPErrorf(http.StatusInternalServerError, "Could not verify organization access.")
	}
	if !hasActiveTenantAssignment {
		return e.NewHTTPErrorf(
			http.StatusForbidden,
			"Your organization is no longer active. Please contact support.",
		)
	}

	return nil
}
