package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/simpledms/simpledms/action/auth"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/model/main/tenantaccess"
	"github.com/simpledms/simpledms/model/main/tenantuser"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/httpx"
)

const (
	ssoAttemptLifetime = 10 * time.Minute

	// A sign-in takes two requests, and the users of an organization often share an address.
	ssoRateLimitWindow = time.Minute
	ssoRateLimit       = 60
)

var (
	errOtherAccount            = errors.New("the provider's user belongs to another account")
	errOrganizationUnavailable = errors.New("the organization is not initialized or in maintenance mode")
)

// ssoHandler redirects to an organization's identity provider and handles the way back. It is
// not an action, because requests to the provider must not hold a database transaction open.
// An owner who is signed in tests the connection with the same requests, and the router sends
// users here whose session the provider has to confirm again.
type ssoHandler struct {
	router            *Router
	oidcClient        func() *sso.OIDCClient
	connectionService *sso.ConnectionService
	rateLimiter       *account.RequestRateLimiter
	// Separate, because a limiter refuses new keys when it is full. Visitors with many addresses
	// could otherwise block the session checks of all users.
	sessionCheckRateLimiter *account.RequestRateLimiter
}

func newSSOHandler(router *Router) *ssoHandler {
	return &ssoHandler{
		router: router,
		// Created at the first request, because a router can be built without infra.
		oidcClient: sync.OnceValue(func() *sso.OIDCClient {
			// In SaaS mode the organizations that configure providers are strangers.
			return sso.NewOIDCClient(!router.infra.SystemConfig().IsSaaSModeEnabled())
		}),
		connectionService:       sso.NewConnectionService(),
		rateLimiter:             account.NewRequestRateLimiter(),
		sessionCheckRateLimiter: account.NewRequestRateLimiter(),
	}
}

func (qq *ssoHandler) register() {
	qq.router.HandleFunc(route.SSOSignInRoute(), qq.signIn)
	qq.router.HandleFunc(route.SSOCallbackRoute(), qq.callback)
}

func (qq *ssoHandler) signIn(rw http.ResponseWriter, req *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	organizationID := req.PathValue("organization_id")
	returnPath := sso.LocalPath(req.URL.Query().Get(route.SSOReturnParam))
	nilableAccount, nilableSession, connection, err := qq.load(rw, req, organizationID)
	if err != nil {
		qq.redirect(rw, req, qq.errorNotice(err).URL("/"))
		return
	}
	isSessionCheck, err := qq.isSessionCheck(req, nilableSession, organizationID, returnPath)
	if err != nil {
		qq.redirect(rw, req, qq.errorNotice(err).URL("/"))
		return
	}
	if !qq.allow(rw, req, nilableAccount, isSessionCheck) {
		return
	}

	resultPath := route.OrganizationSignInPage(organizationID)
	loginHint := ""
	if isSessionCheck {
		if !sso.NewSessionCheck(nilableSession).IsDue() {
			// Another tab was faster.
			qq.redirect(rw, req, returnPath)
			return
		}
		loginHint = nilableAccount.Data.Email.String()
	} else if nilableAccount != nil {
		isOwner, err := qq.isOwner(req, nilableAccount, connection)
		if err != nil || !isOwner {
			// already signed in
			qq.redirect(rw, req, route.Dashboard())
			return
		}
		resultPath = route.OrganizationSettings(organizationID)
	} else if connection.VerifiedAt == nil {
		qq.redirect(rw, req, auth.SSONoticeNotAvailable.URL("/"))
		return
	} else if !qq.isFromOwnSite(req) {
		// Another organization could otherwise sign visitors in to one of its own accounts, where
		// they might upload their documents. The page names the organization first.
		qq.redirect(rw, req, route.OrganizationSignInPage(organizationID))
		return
	}

	attempt := sso.NewSignInAttempt(organizationID, returnPath)
	encodedAttempt, err := attempt.Encode()
	if err != nil {
		qq.redirect(rw, req, auth.SSONoticeFailed.URL(resultPath))
		return
	}
	authCodeURL, err := qq.oidcClient().AuthCodeURL(
		req.Context(),
		connection,
		qq.redirectURL(organizationID),
		attempt,
		loginHint,
	)
	if err != nil {
		if isSessionCheck && errors.Is(err, sso.ErrProviderUnreachable) {
			qq.postponeSessionCheck(rw, req, nilableSession, returnPath)
			return
		}
		if isSessionCheck {
			qq.endSession(rw, req, nilableSession, qq.errorNotice(err))
			return
		}
		qq.redirect(rw, req, qq.errorNotice(err).URL(resultPath))
		return
	}

	http.SetCookie(rw, qq.attemptCookie(
		attempt.State,
		encodedAttempt,
		int(ssoAttemptLifetime.Seconds()),
	))
	qq.redirect(rw, req, authCodeURL)
}

func (qq *ssoHandler) callback(rw http.ResponseWriter, req *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	organizationID := req.PathValue("organization_id")
	query := req.URL.Query()
	state := query.Get("state")

	cookie, cookieErr := req.Cookie(qq.attemptCookieName(state))
	if cookieErr == nil {
		// Every attempt gets one callback, whatever its result.
		http.SetCookie(rw, qq.attemptCookie(state, "", -1))
	}

	nilableAccount, nilableSession, connection, err := qq.load(rw, req, organizationID)
	if err != nil {
		qq.redirect(rw, req, qq.errorNotice(err).URL("/"))
		return
	}
	attempt := new(sso.SignInAttempt)
	if cookieErr == nil {
		if parsed, err := sso.ParseSignInAttempt(cookie.Value); err == nil {
			attempt = parsed
		}
	}
	isOwnAttempt := attempt.Matches(organizationID, state)
	isSessionCheck := false
	if isOwnAttempt {
		isSessionCheck, err = qq.isSessionCheck(req, nilableSession, organizationID, attempt.ReturnPath)
		if err != nil {
			qq.redirect(rw, req, qq.errorNotice(err).URL("/"))
			return
		}
	}
	if !qq.allow(rw, req, nilableAccount, isSessionCheck) {
		return
	}

	resultPath := route.OrganizationSignInPage(organizationID)
	if nilableAccount != nil {
		resultPath = route.Dashboard()
		if isOwner, err := qq.isOwner(req, nilableAccount, connection); err == nil && isOwner {
			resultPath = route.OrganizationSettings(organizationID)
		}
	}

	if !isOwnAttempt || query.Get("code") == "" {
		// The provider reports for example a cancelled sign-in as error.
		log.Printf("sso callback rejected connection_id=%d provider_error=%.200q", connection.ID, query.Get("error"))
		if isSessionCheck {
			qq.endSession(rw, req, nilableSession, auth.SSONoticeNotConfirmed)
			return
		}
		qq.redirect(rw, req, auth.SSONoticeFailed.URL(resultPath))
		return
	}

	user, err := qq.oidcClient().Exchange(
		req.Context(),
		connection,
		qq.redirectURL(organizationID),
		query.Get("code"),
		attempt,
	)
	if err != nil {
		if isSessionCheck && errors.Is(err, sso.ErrProviderUnreachable) {
			qq.postponeSessionCheck(rw, req, nilableSession, attempt.ReturnPath)
			return
		}
		if isSessionCheck {
			qq.endSession(rw, req, nilableSession, auth.SSONoticeNotConfirmed)
			return
		}
		qq.redirect(rw, req, qq.errorNotice(err).URL(resultPath))
		return
	}

	if isSessionCheck {
		qq.confirmSession(rw, req, nilableAccount, nilableSession, connection, user, attempt.ReturnPath)
		return
	}

	// Headers of the signed-in session are only sent after the commit.
	response := newTransactionResponse()
	target, err := qq.finish(
		response,
		// A closed connection between the commits of the two databases would leave half a user.
		req.WithContext(context.WithoutCancel(req.Context())),
		nilableAccount,
		connection,
		user,
		resultPath,
		attempt.ReturnPath,
	)
	if err != nil {
		qq.redirect(rw, req, qq.errorNotice(err).URL(resultPath))
		return
	}
	for _, sessionCookie := range response.Header().Values("Set-Cookie") {
		rw.Header().Add("Set-Cookie", sessionCookie)
	}
	qq.redirect(rw, req, target)
}

// finish signs the user in, or records the successful test of a signed-in owner, and returns
// the page to continue with.
func (qq *ssoHandler) finish(
	rw http.ResponseWriter,
	req *http.Request,
	nilableAccount *account.Account,
	loadedConnection *entmain.SSOConnection,
	user *sso.ProviderUser,
	resultPath string,
	returnPath string,
) (string, error) {
	mainTx, err := qq.router.mainDB.Tx(req.Context(), false)
	if err != nil {
		log.Println(err)
		return "", err
	}
	defer rollbackResponseTransaction(mainTx)

	connection, err := qq.unchangedConnection(req, mainTx, loadedConnection)
	if err != nil {
		return "", err
	}
	if nilableAccount == nil && connection.VerifiedAt == nil {
		return "", sso.ErrNotVerified
	}

	accountx, err := qq.connectionService.ResolveAccount(req.Context(), mainTx, connection, user)
	var nilableTenantTx *enttenant.Tx
	if nilableAccount == nil &&
		errors.Is(err, sso.ErrUnknownEmail) &&
		sso.NewUserCreationRule(connection).Allows(user) {
		nilableTenantTx, err = qq.createUser(req, mainTx, connection, user)
		if nilableTenantTx != nil {
			defer rollbackResponseTransaction(nilableTenantTx)
		}
		if err == nil {
			accountx, err = qq.connectionService.ResolveAccount(req.Context(), mainTx, connection, user)
		}
	}
	if err != nil {
		return "", err
	}

	target := route.Dashboard()
	if nilableAccount != nil {
		if accountx.ID != nilableAccount.Data.ID {
			return auth.SSONoticeOtherAccount.URL(resultPath), nil
		}
		isOwner, err := tenantaccess.NewTenantAccessService().IsActiveTenantOwner(
			req.Context(),
			mainTx,
			accountx.ID,
			connection.TenantID,
		)
		if err != nil {
			log.Println(err)
			return "", err
		}
		if isOwner {
			if err := qq.connectionService.MarkVerified(req.Context(), connection); err != nil {
				log.Println(err)
				return "", err
			}
			target = auth.SSONoticeTested.URL(resultPath)
		}
	} else {
		systemConfig := qq.router.infra.SystemConfig()
		err = auth.CreateSSOSession(
			httpx.NewResponseWriter(rw),
			httpx.NewRequest(req),
			qq.router.newVisitorContext(req, mainTx),
			accountx,
			systemConfig.IsSaaSModeEnabled(),
			systemConfig.AllowInsecureCookies(),
		)
		if err != nil {
			return "", err
		}
		if returnPath != "" {
			target = returnPath
		}
	}

	if err := mainTx.Commit(); err != nil {
		log.Println(err)
		return "", err
	}
	if nilableTenantTx != nil {
		if err := nilableTenantTx.Commit(); err != nil {
			log.Println(err)
			return "", err
		}
	}
	return target, nil
}

// createUser creates the user who signed in for the first time. The caller commits or rolls back
// the returned transaction of the organization's database, which can be open despite an error.
func (qq *ssoHandler) createUser(
	req *http.Request,
	mainTx *entmain.Tx,
	connection *entmain.SSOConnection,
	user *sso.ProviderUser,
) (*enttenant.Tx, error) {
	tenantx, err := connection.QueryTenant().Only(req.Context())
	if err != nil {
		log.Println(err)
		return nil, err
	}
	// The database may be half migrated in maintenance mode.
	if tenantx.InitializedAt == nil || tenantx.MaintenanceModeEnabledAt != nil {
		log.Printf("sso user not created, organization unavailable tenant_id=%d", tenantx.ID)
		return nil, errOrganizationUnavailable
	}
	tenantDB, err := qq.router.tenantDBs.LoadOrOpen(tenantx)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	tenantTx, err := tenantDB.Tx(req.Context(), false)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	usersPath := route.ManageUsersOfTenant(tenantx.PublicID.String())
	return tenantTx, tenantuser.CreateFromProvider(
		qq.router.newVisitorContext(req, mainTx),
		tenantTx,
		tenantx,
		user,
		qq.router.infra.SystemConfig().AbsoluteURL(usersPath),
	)
}

// unchangedConnection loads the connection again, because requests to the provider take time.
func (qq *ssoHandler) unchangedConnection(
	req *http.Request,
	mainTx *entmain.Tx,
	loaded *entmain.SSOConnection,
) (*entmain.SSOConnection, error) {
	connection, err := qq.connectionService.ByTenantID(req.Context(), mainTx, loaded.TenantID)
	if err != nil {
		return nil, err
	}
	if connection.ID != loaded.ID ||
		connection.Issuer != loaded.Issuer ||
		connection.ClientID != loaded.ClientID {
		return nil, sso.ErrConnectionChanged
	}
	return connection, nil
}

// isSessionCheck reports whether the request lets the provider confirm the current session. Only
// the organization that owns the account can do that. Otherwise the users of one organization
// could prolong their sessions with the connection of another.
func (qq *ssoHandler) isSessionCheck(
	req *http.Request,
	nilableSession *entmain.Session,
	organizationID string,
	returnPath string,
) (bool, error) {
	if returnPath == "" || nilableSession == nil || !nilableSession.IsSSOSession {
		return false, nil
	}
	mainTx, err := qq.router.mainDB.Tx(req.Context(), true)
	if err != nil {
		log.Println(err)
		return false, err
	}
	defer rollbackResponseTransaction(mainTx)

	owningOrganizationID, err := qq.connectionService.OrganizationIDByAccount(
		req.Context(),
		mainTx,
		nilableSession.AccountID,
	)
	if errors.Is(err, sso.ErrNotConfigured) {
		return false, nil
	}
	return owningOrganizationID == organizationID, err
}

// confirmSession keeps the session if the provider's user is the one who signed in with it.
func (qq *ssoHandler) confirmSession(
	rw http.ResponseWriter,
	req *http.Request,
	accountm *account.Account,
	sessionx *entmain.Session,
	loadedConnection *entmain.SSOConnection,
	user *sso.ProviderUser,
	returnPath string,
) {
	err := qq.updateSession(req, func(mainTx *entmain.Tx) error {
		connection, err := qq.unchangedConnection(req, mainTx, loadedConnection)
		if err != nil {
			return err
		}
		accountx, err := qq.connectionService.ResolveAccount(req.Context(), mainTx, connection, user)
		if err != nil {
			return err
		}
		if accountx.ID != accountm.Data.ID {
			// The rollback also removes a link that was just created for the other account.
			return errOtherAccount
		}
		return qq.connectionService.ConfirmSession(req.Context(), mainTx, sessionx.ID)
	})
	if err != nil {
		notice := qq.errorNotice(err)
		if notice == auth.SSONoticeFailed {
			notice = auth.SSONoticeNotConfirmed
		}
		qq.endSession(rw, req, sessionx, notice)
		return
	}
	qq.redirect(rw, req, returnPath)
}

// postponeSessionCheck lets users continue while the provider is down. Only a failed connection
// to the provider may lead here, because users can send any callback themselves.
func (qq *ssoHandler) postponeSessionCheck(
	rw http.ResponseWriter,
	req *http.Request,
	sessionx *entmain.Session,
	returnPath string,
) {
	err := qq.updateSession(req, func(mainTx *entmain.Tx) error {
		return qq.connectionService.PostponeSessionCheck(req.Context(), mainTx, sessionx.ID)
	})
	if err != nil {
		qq.endSession(rw, req, sessionx, auth.SSONoticeProviderUnavailable)
		return
	}
	log.Printf("sso session check postponed account_id=%d", sessionx.AccountID)
	qq.redirect(rw, req, returnPath)
}

func (qq *ssoHandler) endSession(
	rw http.ResponseWriter,
	req *http.Request,
	sessionx *entmain.Session,
	notice auth.SSONotice,
) {
	err := qq.updateSession(req, func(mainTx *entmain.Tx) error {
		_, err := mainTx.Session.Delete().Where(session.ID(sessionx.ID)).Exec(req.Context())
		return err
	})
	if err != nil {
		// The session stays unusable until a check succeeds.
		log.Println(err)
	}
	log.Printf("sso session ended account_id=%d notice=%s", sessionx.AccountID, notice)
	cookiex.InvalidateSessionCookie(
		httpx.NewResponseWriter(rw),
		qq.router.infra.SystemConfig().AllowInsecureCookies(),
	)
	qq.redirect(rw, req, notice.URL(route.OrganizationSignInPage(req.PathValue("organization_id"))))
}

func (qq *ssoHandler) updateSession(req *http.Request, update func(mainTx *entmain.Tx) error) error {
	mainTx, err := qq.router.mainDB.Tx(req.Context(), false)
	if err != nil {
		log.Println(err)
		return err
	}
	defer rollbackResponseTransaction(mainTx)

	if err := update(mainTx); err != nil {
		return err
	}
	if err := mainTx.Commit(); err != nil {
		log.Println(err)
		return err
	}
	return nil
}

// load returns the signed-in account and its session, or nil for visitors, and the
// organization's connection.
func (qq *ssoHandler) load(
	rw http.ResponseWriter,
	req *http.Request,
	organizationID string,
) (*account.Account, *entmain.Session, *entmain.SSOConnection, error) {
	mainTx, err := qq.router.mainDB.Tx(req.Context(), true)
	if err != nil {
		log.Println(err)
		return nil, nil, nil, err
	}
	defer rollbackResponseTransaction(mainTx)

	nilableAccount, _, nilableSession, err := qq.router.authenticateAccount(
		httpx.NewResponseWriter(rw),
		httpx.NewRequest(req),
		mainTx,
		true,
	)
	// An expired session was removed, so the user continues as a visitor.
	if err != nil && !errors.Is(err, ErrSessionNotFound) {
		return nil, nil, nil, err
	}
	connection, err := qq.connectionService.ByOrganizationID(req.Context(), mainTx, organizationID)
	if err != nil {
		return nil, nil, nil, err
	}
	return nilableAccount, nilableSession, connection, nil
}

func (qq *ssoHandler) isOwner(
	req *http.Request,
	accountm *account.Account,
	connection *entmain.SSOConnection,
) (bool, error) {
	mainTx, err := qq.router.mainDB.Tx(req.Context(), true)
	if err != nil {
		log.Println(err)
		return false, err
	}
	defer rollbackResponseTransaction(mainTx)

	return tenantaccess.NewTenantAccessService().IsActiveTenantOwner(
		req.Context(),
		mainTx,
		accountm.Data.ID,
		connection.TenantID,
	)
}

// allow answers the request itself if there were too many. Session checks count by account,
// because all users of an office can share one address. They end in an error page, as a redirect
// would start the next check.
func (qq *ssoHandler) allow(
	rw http.ResponseWriter,
	req *http.Request,
	nilableAccount *account.Account,
	isSessionCheck bool,
) bool {
	if isSessionCheck {
		key := fmt.Sprintf("sso-account:%d", nilableAccount.Data.ID)
		if qq.sessionCheckRateLimiter.Allow(key, ssoRateLimitWindow, ssoRateLimit) {
			return true
		}
		qq.renderTooManySessionChecks(rw, req, nilableAccount)
		return false
	}
	key := "sso-ip:" + clientNetwork(req)
	if qq.rateLimiter.Allow(key, ssoRateLimitWindow, ssoRateLimit) {
		return true
	}
	qq.redirect(rw, req, auth.SSONoticeRateLimited.URL("/"))
	return false
}

func (qq *ssoHandler) renderTooManySessionChecks(
	rw http.ResponseWriter,
	req *http.Request,
	accountm *account.Account,
) {
	mainTx, err := qq.router.mainDB.Tx(req.Context(), true)
	if err != nil {
		log.Println(err)
		rw.WriteHeader(http.StatusInternalServerError)
		return
	}
	defer rollbackResponseTransaction(mainTx)
	visitorCtx := qq.router.newVisitorContext(req, mainTx)
	qq.router.renderError(
		httpx.NewResponseWriter(rw),
		httpx.NewRequest(req),
		// Shows the page in the language of the account.
		ctxx.NewMainContext(
			visitorCtx, accountm.Data, qq.router.i18n, qq.router.mainDB, qq.router.tenantDBs, true,
		),
		http.StatusTooManyRequests,
		"Too many sign-in attempts. Please try again in a minute.",
	)
}

// isFromOwnSite reports whether one of the application's own pages led here. Links in emails and
// other applications count as foreign too. Browsers leave Sec-Fetch-Site out without HTTPS, and
// older ones always do.
func (qq *ssoHandler) isFromOwnSite(req *http.Request) bool {
	if site := req.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	return strings.HasPrefix(req.Referer(), qq.router.infra.SystemConfig().AbsoluteURL("/"))
}

// clientNetwork returns the /64 network of IPv6 clients, because each of them has a whole one.
// With single addresses one client could fill the limiter, which then refuses all other visitors.
func clientNetwork(req *http.Request) string {
	clientIP := httpx.NewRequest(req).ClientIP()
	addr, err := netip.ParseAddr(clientIP)
	if err != nil || !addr.Is6() {
		return clientIP
	}
	prefix, err := addr.WithZone("").Prefix(64)
	if err != nil {
		return clientIP
	}
	return prefix.String()
}

func (qq *ssoHandler) redirectURL(organizationID string) string {
	return qq.router.infra.SystemConfig().AbsoluteURL(route.SSOCallback(organizationID))
}

func (qq *ssoHandler) redirect(rw http.ResponseWriter, req *http.Request, target string) {
	http.Redirect(rw, req, target, http.StatusSeeOther)
}

// attemptCookieName uses the __Host- prefix, which keeps other subdomains from setting the
// cookie, where browsers accept it. The state keeps the attempts of several tabs apart, which
// are often checked at the same time.
func (qq *ssoHandler) attemptCookieName(state string) string {
	if qq.router.infra.SystemConfig().AllowInsecureCookies() {
		return "simpledms_sso_" + state
	}
	return "__Host-simpledms_sso_" + state
}

func (qq *ssoHandler) attemptCookie(state, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     qq.attemptCookieName(state),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   !qq.router.infra.SystemConfig().AllowInsecureCookies(),
		// Lax cookies are sent with the provider's redirect, a top-level navigation.
		SameSite: http.SameSiteLaxMode,
	}
}

func (qq *ssoHandler) errorNotice(err error) auth.SSONotice {
	switch {
	case errors.Is(err, sso.ErrNotConfigured), errors.Is(err, sso.ErrNotVerified):
		return auth.SSONoticeNotAvailable
	case errors.Is(err, errOtherAccount):
		return auth.SSONoticeOtherAccount
	case errors.Is(err, sso.ErrInvalidIssuer),
		errors.Is(err, sso.ErrProviderUnavailable),
		errors.Is(err, sso.ErrProviderUnreachable):
		return auth.SSONoticeProviderUnavailable
	case errors.Is(err, sso.ErrNoAccount):
		return auth.SSONoticeNoAccount
	case errors.Is(err, sso.ErrAdminNotAllowed):
		return auth.SSONoticeAdminNotAllowed
	case errors.Is(err, sso.ErrEmailUnverified):
		return auth.SSONoticeEmailUnverified
	case errors.Is(err, sso.ErrAccountLinked):
		return auth.SSONoticeAccountLinked
	default:
		return auth.SSONoticeFailed
	}
}
