package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/action/auth"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/mail"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entmain/ssoconnection"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/accountutil"
	"github.com/simpledms/simpledms/util/cookiex"
)

const ssoTestOrigin = "https://dms.example.com"

// ssoTestOrganization is an organization with its own provider and a signed-in owner.
type ssoTestOrganization struct {
	harness  *actionTestHarness
	provider *ssoTestProvider
	tenant   *entmain.Tenant
	id       string
	owner    *entmain.Account
	browser  *ssoTestBrowser
}

// ssoTestBrowser keeps cookies between requests.
type ssoTestBrowser struct {
	t       *testing.T
	harness *actionTestHarness
	cookies map[string]string
}

func newSSOTestHarness(t *testing.T) *actionTestHarness {
	t.Helper()
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", ssoTestOrigin)
	// The test provider listens on a loopback address, which SaaS mode blocks.
	harness := newActionTestHarnessWithSaaS(t, false)
	harness.router.RegisterPage(route.DashboardRoute(), harness.actions.Dashboard.DashboardPage.Handler)
	harness.router.RegisterPage(
		route.OrganizationSettingsRoute(),
		harness.actions.Dashboard.OrganizationSettingsPage.Handler,
	)
	harness.router.RegisterOrganizationSignInPage(
		route.OrganizationSignInPageRoute(),
		harness.actions.Auth.OrganizationSignInPage.Handler,
	)
	return harness
}

func newSSOTestBrowser(t *testing.T, harness *actionTestHarness) *ssoTestBrowser {
	return &ssoTestBrowser{t: t, harness: harness, cookies: map[string]string{}}
}

func newSSOTestOrganization(t *testing.T, harness *actionTestHarness, ownerEmail string) *ssoTestOrganization {
	t.Helper()
	owner, tenantx := signUpAccount(t, harness, ownerEmail)
	initTenantDB(t, harness, tenantx)
	browser := newSSOTestBrowser(t, harness)
	browser.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(t, harness, owner.ID)
	return &ssoTestOrganization{
		harness:  harness,
		provider: newSSOTestProvider(t),
		tenant:   tenantx,
		id:       tenantx.PublicID.String(),
		owner:    owner,
		browser:  browser,
	}
}

func (qq *ssoTestBrowser) do(req *http.Request) *httptest.ResponseRecorder {
	qq.t.Helper()
	for name, value := range qq.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	rr := httptest.NewRecorder()
	qq.harness.router.ServeHTTP(rr, req)
	for _, cookie := range rr.Result().Cookies() {
		if cookie.MaxAge < 0 {
			delete(qq.cookies, cookie.Name)
		} else {
			qq.cookies[cookie.Name] = cookie.Value
		}
	}
	return rr
}

func (qq *ssoTestBrowser) get(target string) *httptest.ResponseRecorder {
	qq.t.Helper()
	return qq.do(httptest.NewRequest(http.MethodGet, strings.TrimPrefix(target, ssoTestOrigin), nil))
}

func (qq *ssoTestBrowser) post(endpoint, currentPath string, form url.Values) *httptest.ResponseRecorder {
	qq.t.Helper()
	req := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", ssoTestOrigin+currentPath)
	return qq.do(req)
}

// start opens the organization's sign-in link and returns the provider's page.
func (qq *ssoTestBrowser) start(organization *ssoTestOrganization) string {
	qq.t.Helper()
	location := qq.get(route.SSOSignIn(organization.id)).Header().Get("Location")
	if !strings.HasPrefix(location, organization.provider.issuer()+"/authorize?") {
		qq.t.Fatalf("expected redirect to provider, got %q", location)
	}
	return location
}

// signIn passes the whole flow and returns the page the user ends on.
func (qq *ssoTestBrowser) signIn(organization *ssoTestOrganization, claims map[string]any) string {
	qq.t.Helper()
	callback := organization.provider.authorize(qq.start(organization), claims)
	return qq.get(callback).Header().Get("Location")
}

func (qq *ssoTestBrowser) requireSignedOut() {
	qq.t.Helper()
	if _, isSignedIn := qq.cookies[cookiex.SessionCookieName()]; isSignedIn {
		qq.t.Fatal("expected no session")
	}
}

func (qq *ssoTestOrganization) command(endpoint string, form url.Values) *httptest.ResponseRecorder {
	qq.browser.t.Helper()
	return qq.browser.post(endpoint, route.OrganizationSettings(qq.id), form)
}

func (qq *ssoTestOrganization) save(issuer, clientID, clientSecret string) *httptest.ResponseRecorder {
	qq.browser.t.Helper()
	return qq.command(qq.harness.actions.Dashboard.SaveSSOConnectionCmd.Endpoint(), url.Values{
		"Issuer":       {issuer},
		"ClientID":     {clientID},
		"ClientSecret": {clientSecret},
	})
}

func (qq *ssoTestOrganization) connect() {
	qq.browser.t.Helper()
	requireSSOStatus(qq.browser.t, qq.save(qq.provider.issuer(), ssoTestClientID, ssoTestClientSecret), http.StatusOK)
}

// test lets the owner pass the sign-in, which releases the connection for other users.
func (qq *ssoTestOrganization) test() {
	qq.browser.t.Helper()
	location := qq.browser.signIn(qq, ssoClaims("owner-subject", qq.owner.Email.String()))
	requireSSONotice(qq.browser.t, location, auth.SSONoticeTested)
}

func (qq *ssoTestOrganization) require(isRequired string) *httptest.ResponseRecorder {
	qq.browser.t.Helper()
	return qq.command(
		qq.harness.actions.Dashboard.ToggleSSORequirementCmd.Endpoint(),
		url.Values{"IsRequired": {isRequired}},
	)
}

func (qq *ssoTestOrganization) enableOwnerPasskey() {
	qq.harness.mainDB.ReadWriteConn.Account.UpdateOneID(qq.owner.ID).
		SetPasskeyLoginEnabled(true).
		ExecX(context.Background())
}

func (qq *ssoTestOrganization) connection() *entmain.SSOConnection {
	return qq.harness.mainDB.ReadWriteConn.SSOConnection.Query().
		Where(ssoconnection.TenantID(qq.tenant.ID)).
		OnlyX(context.Background())
}

func (qq *ssoTestOrganization) identityCount() int {
	return qq.connection().QueryIdentities().CountX(context.Background())
}

// addUser creates a user whose account belongs to the organization, like the user management.
func (qq *ssoTestOrganization) addUser(email string, role tenantrole.TenantRole) *entmain.Account {
	qq.browser.t.Helper()
	accountx := createTenantUser(qq.browser.t, qq.harness, qq.tenant, email, role)
	qq.harness.mainDB.ReadWriteConn.TenantAccountAssignment.Update().
		Where(tenantaccountassignment.AccountID(accountx.ID)).
		SetIsOwningTenant(true).
		ExecX(context.Background())
	return accountx
}

func ssoClaims(subject, email string) map[string]any {
	return map[string]any{"sub": subject, "email": email}
}

func requireSSOStatus(t *testing.T, rr *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rr.Code != want {
		t.Fatalf("status = %d, want %d; body: %s", rr.Code, want, rr.Body.String())
	}
}

func requireSSONotice(t *testing.T, location string, notice auth.SSONotice) {
	t.Helper()
	if !strings.HasSuffix(location, notice.URL("")) {
		t.Fatalf("expected notice %q, got location %q", notice, location)
	}
}

func requireSSODashboard(t *testing.T, location string) {
	t.Helper()
	if location != route.Dashboard() {
		t.Fatalf("expected dashboard, got %q", location)
	}
}

// requireSSOSignedIn opens the dashboard, which sends users with one organization on to it.
func requireSSOSignedIn(t *testing.T, browser *ssoTestBrowser) {
	t.Helper()
	response := browser.get(route.Dashboard())
	if location := response.Header().Get("Location"); !strings.HasPrefix(location, "/org/") {
		t.Fatalf("expected redirect to the organization, got status %d and %q", response.Code, location)
	}
}

func TestSSOConnectionServesVisitorsOnlyAfterOwnerTestedIt(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.addUser("user@example.com", tenantrole.User)
	organization.connect()

	visitor := newSSOTestBrowser(t, harness)
	requireSSONotice(
		t,
		visitor.get(route.SSOSignIn(organization.id)).Header().Get("Location"),
		auth.SSONoticeNotAvailable,
	)

	organization.test()
	settings := organization.browser.get(auth.SSONoticeTested.URL(route.OrganizationSettings(organization.id)))
	requireSSOStatus(t, settings, http.StatusOK)
	for _, text := range []string{
		"The SSO connection works.",
		ssoTestOrigin + route.SSOCallback(organization.id),
		"Require SSO",
	} {
		if !strings.Contains(settings.Body.String(), text) {
			t.Errorf("expected settings to contain %q", text)
		}
	}

	requireSSODashboard(t, visitor.signIn(organization, ssoClaims("user-subject", "User@Example.com")))
	requireSSOSignedIn(t, visitor)
}

// A disabled user of the provider must lose access, so sessions end without renewal.
func TestSSOSessionEndsAfterTwelveHoursWithoutRenewal(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.addUser("user@example.com", tenantrole.User)
	organization.connect()
	organization.test()
	browser := newSSOTestBrowser(t, harness)
	requireSSODashboard(t, browser.signIn(organization, ssoClaims("user-subject", "user@example.com")))

	sessionQuery := harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.Value(sessionmodel.HashValue(browser.cookies[cookiex.SessionCookieName()])))
	sessionx := sessionQuery.Clone().OnlyX(context.Background())
	if !sessionx.IsSSOSession || sessionx.ExpiresAt.After(time.Now().Add(12*time.Hour)) {
		t.Fatalf("expected SSO session of at most 12 hours, got %+v", sessionx)
	}

	expiresAt := time.Now().Add(time.Hour).Truncate(time.Second)
	harness.mainDB.ReadWriteConn.Session.UpdateOne(sessionx).SetExpiresAt(expiresAt).ExecX(context.Background())
	requireSSOSignedIn(t, browser)
	if got := sessionQuery.Clone().OnlyX(context.Background()).ExpiresAt; !got.Equal(expiresAt) {
		t.Fatalf("session was renewed from %s to %s", expiresAt, got)
	}

	// The server refuses the session, even if a browser keeps the cookie.
	harness.mainDB.ReadWriteConn.Session.UpdateOne(sessionx).
		SetExpiresAt(time.Now().Add(-time.Second)).
		ExecX(context.Background())
	if location := browser.get(route.Dashboard()).Header().Get("Location"); location != "/" {
		t.Fatalf("expected expired session to lead to the sign-in page, got %q", location)
	}
}

// newSSOCheckTest returns an organization and the browser of a member who signed in with SSO.
func newSSOCheckTest(t *testing.T) (*ssoTestOrganization, *ssoTestBrowser) {
	t.Helper()
	harness := newSSOTestHarness(t)
	harness.router.RegisterPage(route.AccountRoute(), harness.actions.Dashboard.AccountPage.Handler)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	return organization, organization.invite("user@example.com", tenantrole.User)
}

func (qq *ssoTestBrowser) session() *entmain.SessionQuery {
	return qq.harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.Value(sessionmodel.HashValue(qq.cookies[cookiex.SessionCookieName()])))
}

// setCheckDueSince moves the time at which the provider has to confirm the session.
func (qq *ssoTestBrowser) setCheckDueSince(since time.Duration) {
	qq.t.Helper()
	qq.session().OnlyX(context.Background()).Update().
		SetSSOCheckDueAt(time.Now().Add(-since)).
		ExecX(context.Background())
}

// startCheck visits a page and returns the provider's page the browser is led to.
func (qq *ssoTestBrowser) startCheck(organization *ssoTestOrganization, path string) string {
	qq.t.Helper()
	location := qq.get(path).Header().Get("Location")
	if location != route.SSOSessionCheck(organization.id, path) {
		qq.t.Fatalf("expected %q to lead to the session check, got %q", path, location)
	}
	return qq.get(location).Header().Get("Location")
}

func TestSSOSessionCheckReturnsToTheSamePage(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	path := route.Account() + "?a=b"
	requireSSOStatus(t, browser.get(path), http.StatusOK)
	if due := browser.session().OnlyX(context.Background()).SSOCheckDueAt; due == nil ||
		due.After(time.Now().Add(45*time.Minute)) {
		t.Fatalf("expected the first check within 45 minutes, got %v", due)
	}

	browser.setCheckDueSince(time.Second)
	providerPage := browser.startCheck(organization, path)
	if !strings.Contains(providerPage, "login_hint=user%40example.com") {
		t.Fatalf("expected a login hint in %q", providerPage)
	}
	callback := organization.provider.authorize(providerPage, ssoClaims("user@example.com", "user@example.com"))
	if location := browser.get(callback).Header().Get("Location"); location != path {
		t.Fatalf("expected return to %q, got %q", path, location)
	}
	requireSSOStatus(t, browser.get(path), http.StatusOK)
}

// Together with the first check after 45 minutes, a disabled user keeps access for an hour.
func TestDisabledProviderUserLosesAccess(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	actions := organization.harness.actions
	query := actions.Dashboard.AccountCardsPartial.Endpoint()
	command := func() *httptest.ResponseRecorder {
		return browser.post(actions.Auth.SetInitialPasswordCmd.Endpoint(), route.Account(), url.Values{
			"NewPassword":     {"supersecret-123"},
			"ConfirmPassword": {"supersecret-123"},
		})
	}

	browser.setCheckDueSince(14 * time.Minute)
	if rr := browser.post(query, route.Account(), nil); rr.Code != http.StatusOK ||
		rr.Header().Get("HX-Redirect") != "" {
		t.Fatalf("expected open pages to work shortly after the check is due, got %d", rr.Code)
	}

	browser.setCheckDueSince(15 * time.Minute)
	requireSSOStatus(t, command(), http.StatusUnauthorized)
	rr := browser.post(query, route.Account(), nil)
	want := route.SSOSessionCheck(organization.id, route.Account())
	if got := rr.Header().Get("HX-Redirect"); got != want || rr.Body.Len() != 0 {
		t.Fatalf("HX-Redirect = %q with %d bytes, want %q without content", got, rr.Body.Len(), want)
	}
	image := httptest.NewRequest(http.MethodGet, route.Account(), nil)
	image.Header.Set("Sec-Fetch-Dest", "image")
	requireSSOStatus(t, browser.do(image), http.StatusUnauthorized)

	providerPage := browser.startCheck(organization, route.Account())
	callback := organization.provider.authorize(providerPage, nil)
	denied := strings.Replace(callback, "code=", "error=access_denied&ignored=", 1)
	requireSSONotice(t, browser.get(denied).Header().Get("Location"), auth.SSONoticeNotConfirmed)
	browser.requireSignedOut()
	count := organization.harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.IsSSOSession(true)).
		CountX(context.Background())
	if count != 0 {
		t.Fatalf("expected the session to be deleted, got %d", count)
	}
}

func TestOverdueSSOSessionCanSignOut(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	browser.setCheckDueSince(time.Hour)
	endpoint := organization.harness.actions.Auth.SignOutCmd.Endpoint()
	requireSSOStatus(t, browser.post(endpoint, route.Dashboard(), nil), http.StatusOK)
	browser.requireSignedOut()
}

func TestSSOSessionCheckEndsSessionForAnotherUser(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	browser.setCheckDueSince(time.Second)
	providerPage := browser.startCheck(organization, route.Account())
	callback := organization.provider.authorize(providerPage, ssoClaims("owner-subject", "owner@example.com"))
	requireSSONotice(t, browser.get(callback).Header().Get("Location"), auth.SSONoticeOtherAccount)
	browser.requireSignedOut()
}

// On a shared computer, somebody else can still be signed in at the provider.
func TestSSOSessionCheckDoesNotLinkAnotherUser(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	organization.createUser("other@example.com", tenantrole.User)
	other := organization.accountByEmail("other@example.com")
	createSessionForAccountForRulesTest(t, organization.harness, other.ID)
	linkCount := organization.identityCount()

	browser.setCheckDueSince(time.Second)
	callback := organization.provider.authorize(
		browser.startCheck(organization, route.Account()),
		ssoClaims("other-subject", "other@example.com"),
	)
	requireSSONotice(t, browser.get(callback).Header().Get("Location"), auth.SSONoticeOtherAccount)
	if got := organization.identityCount(); got != linkCount {
		t.Fatalf("expected no new link, got %d links instead of %d", got, linkCount)
	}
	sessions := organization.harness.mainDB.ReadWriteConn.Session.Query().Where(session.AccountID(other.ID))
	if sessions.CountX(context.Background()) != 1 {
		t.Fatal("expected the other user to stay signed in")
	}
}

// Another organization could otherwise sign visitors in to its own account with a link.
func TestSSOLinkOfAnotherSiteAsksBeforeSignIn(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	visit := func(browser *ssoTestBrowser, target, site string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Sec-Fetch-Site", site)
		return browser.do(req)
	}

	visitor := newSSOTestBrowser(t, harness)
	for _, site := range []string{"cross-site", "same-site"} {
		location := visit(visitor, route.SSOSignIn(organization.id), site).Header().Get("Location")
		if location != route.OrganizationSignInPage(organization.id) {
			t.Fatalf("%s: expected the organization's page, got %q", site, location)
		}
	}
	page := visit(visitor, route.OrganizationSignInPage(organization.id), "cross-site").Body.String()
	if !strings.Contains(page, "Sign in to «"+organization.tenant.Name+"»") ||
		!strings.Contains(page, `href="`+route.SSOSignIn(organization.id)+`"`) {
		t.Fatalf("expected a page that names the organization, got %s", page)
	}
	// The page's button and the shared sign-in page lead directly to the provider.
	for _, site := range []string{"same-origin", "none"} {
		location := visit(visitor, route.SSOSignIn(organization.id), site).Header().Get("Location")
		if !strings.HasPrefix(location, organization.provider.issuer()) {
			t.Fatalf("%s: expected the provider, got %q", site, location)
		}
	}
}

func TestOrganizationSignInPage(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	page := route.OrganizationSignInPage(organization.id)

	// Visitors cannot tell an organization without a usable connection from an unknown one.
	visitor := newSSOTestBrowser(t, harness)
	for _, target := range []string{page, route.OrganizationSignInPage("unknown")} {
		requireSSONotice(t, visitor.get(target).Header().Get("Location"), auth.SSONoticeNotAvailable)
	}

	organization.test()
	requireSSOStatus(t, visitor.get(page), http.StatusOK)
	requireSSODashboard(t, organization.browser.get(page).Header().Get("Location"))

	// A failed sign-in, the sign-out and a bookmark after the session expired all lead to the page.
	failed := visitor.get(route.SSOCallback(organization.id) + "?state=unknown").Header().Get("Location")
	if failed != auth.SSONoticeFailed.URL(page) {
		t.Fatalf("expected the failure on the organization's page, got %q", failed)
	}
	if body := visitor.get(failed).Body.String(); !strings.Contains(body, "SSO sign-in failed.") {
		t.Fatal("expected the page to show the failure")
	}
	user := organization.invite("user@example.com", tenantrole.User)
	user.session().OnlyX(context.Background()).Update().
		SetExpiresAt(time.Now().Add(-time.Second)).
		ExecX(context.Background())
	if location := user.get(page).Header().Get("Location"); location != page {
		t.Fatalf("expected the page without the expired session, got %q", location)
	}
	requireSSOStatus(t, user.get(page), http.StatusOK)
	requireSSODashboard(t, user.signIn(organization, ssoClaims("user@example.com", "user@example.com")))
	signOut := user.post(harness.actions.Auth.SignOutCmd.Endpoint(), route.Dashboard(), nil)
	if got := signOut.Header().Get("HX-Redirect"); got != page {
		t.Fatalf("expected the sign-out to lead to the organization's page, got %q", got)
	}
}

func TestSSOSessionChecksOfSeveralTabsDoNotDisturbEachOther(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	browser.setCheckDueSince(time.Second)
	claims := ssoClaims("user@example.com", "user@example.com")
	paths := []string{route.Account(), route.Account() + "?tab=2"}
	var callbacks []string
	for _, path := range paths {
		callbacks = append(callbacks, organization.provider.authorize(browser.startCheck(organization, path), claims))
	}

	// A callback nobody started must not end the session.
	foreign := browser.get(route.SSOCallback(organization.id) + "?state=foreign&error=access_denied")
	requireSSONotice(t, foreign.Header().Get("Location"), auth.SSONoticeFailed)
	for i, callback := range callbacks {
		if location := browser.get(callback).Header().Get("Location"); location != paths[i] {
			t.Fatalf("tab %d: expected return to %q, got %q", i, paths[i], location)
		}
	}
	requireSSOSignedIn(t, browser)
}

func TestUnreachableProviderPostponesSSOSessionCheck(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	expiresAt := browser.session().OnlyX(context.Background()).ExpiresAt
	organization.provider.server.Close()
	browser.setCheckDueSince(time.Hour)

	if location := browser.startCheck(organization, route.Account()); location != route.Account() {
		t.Fatalf("expected return to the page, got %q", location)
	}
	requireSSOStatus(t, browser.get(route.Account()), http.StatusOK)
	sessionx := browser.session().OnlyX(context.Background())
	if sessionx.SSOCheckDueAt.After(time.Now().Add(15*time.Minute)) || !sessionx.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("expected a retry within 15 minutes and the same expiry, got %+v", sessionx)
	}
}

func TestOnlyProviderOutagePostponesSSOSessionCheck(t *testing.T) {
	for status, isPostponed := range map[int]bool{
		http.StatusServiceUnavailable: true,
		http.StatusNotFound:           false,
		http.StatusTooManyRequests:    false,
	} {
		organization, browser := newSSOCheckTest(t)
		organization.provider.discoveryStatus = status
		browser.setCheckDueSince(time.Second)
		location := browser.startCheck(organization, route.Account())
		if isPostponed {
			if location != route.Account() {
				t.Fatalf("%d: expected return to the page, got %q", status, location)
			}
			continue
		}
		requireSSONotice(t, location, auth.SSONoticeProviderUnavailable)
		browser.requireSignedOut()
	}
}

// Otherwise a disabled user could prolong the session with a connection that never answers.
func TestOtherOrganizationCannotPostponeSSOSessionCheck(t *testing.T) {
	_, browser := newSSOCheckTest(t)
	other := newSSOTestOrganization(t, browser.harness, "other@example.com")
	other.connect()
	other.test()
	other.provider.server.Close()
	browser.setCheckDueSince(time.Hour)
	before := browser.session().OnlyX(context.Background()).SSOCheckDueAt

	browser.get(route.SSOSessionCheck(other.id, route.Account()))
	if after := browser.session().OnlyX(context.Background()).SSOCheckDueAt; !after.Equal(*before) {
		t.Fatalf("check moved from %s to %s", before, after)
	}
}

func TestOwnerWhoRemovedSSOStaysSignedIn(t *testing.T) {
	organization, _ := newSSOCheckTest(t)
	owner := newSSOTestBrowser(t, organization.harness)
	requireSSODashboard(t, owner.signIn(organization, ssoClaims("owner-subject", "owner@example.com")))
	requireSSOStatus(t, owner.post(
		organization.harness.actions.Dashboard.DeleteSSOConnectionCmd.Endpoint(),
		route.OrganizationSettings(organization.id),
		nil,
	), http.StatusOK)
	owner.setCheckDueSince(time.Hour)
	requireSSOStatus(t, owner.get(route.OrganizationSettings(organization.id)), http.StatusOK)
}

func TestSSOSettingsExplainWhatIsMissing(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	requireTexts := func(texts map[string]bool) {
		t.Helper()
		body := organization.browser.get(route.OrganizationSettings(organization.id)).Body.String()
		for text, want := range texts {
			if got := strings.Contains(body, text); got != want {
				t.Errorf("settings contain %q = %t, want %t", text, got, want)
			}
		}
	}
	const testHint = "after you have tested the connection"
	const passkeyHint = "Register a passkey for your account first."
	toggle := harness.actions.Dashboard.ToggleSSORequirementCmd.Endpoint()

	organization.connect()
	requireTexts(map[string]bool{testHint: true, passkeyHint: false, toggle: false})
	organization.test()
	requireTexts(map[string]bool{testHint: false, passkeyHint: true, "Register passkey": true, toggle: false})
	organization.enableOwnerPasskey()
	requireTexts(map[string]bool{testHint: false, passkeyHint: false, toggle: true})
}

// The provider decides on the second factor, so nobody has to register a passkey.
func TestSSOSessionIsExemptFromPasskeyEnforcement(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	userAccount := organization.addUser("user@example.com", tenantrole.User)
	organization.connect()
	organization.test()
	harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(organization.tenant.ID).
		SetPasskeyAuthEnforced(true).
		ExecX(context.Background())

	ssoBrowser := newSSOTestBrowser(t, harness)
	requireSSODashboard(t, ssoBrowser.signIn(organization, ssoClaims("user-subject", "user@example.com")))
	requireSSOSignedIn(t, ssoBrowser)

	otherBrowser := newSSOTestBrowser(t, harness)
	otherBrowser.cookies[cookiex.SessionCookieName()] =
		createSessionForAccountForRulesTest(t, harness, userAccount.ID)
	// shows the passkey setup instead of the organization
	requireSSOStatus(t, otherBrowser.get(route.Dashboard()), http.StatusOK)
}

func TestSSOReadsMissingEmailFromUserInfoOfTheSameSubject(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.addUser("user@example.com", tenantrole.User)
	organization.connect()
	organization.test()
	idTokenClaims := map[string]any{"sub": "user-subject"}

	organization.provider.userInfo = ssoClaims("other-subject", "user@example.com")
	browser := newSSOTestBrowser(t, harness)
	requireSSONotice(t, browser.signIn(organization, idTokenClaims), auth.SSONoticeNoAccount)
	browser.requireSignedOut()

	organization.provider.userInfo = ssoClaims("user-subject", "user@example.com")
	requireSSODashboard(t, browser.signIn(organization, idTokenClaims))
}

// Each organization controls its provider, so a provider can claim any email.
func TestSSOProviderCannotSignInAccountsOfOtherOrganizations(t *testing.T) {
	harness := newSSOTestHarness(t)
	attacker := newSSOTestOrganization(t, harness, "attacker@example.com")
	victim := newSSOTestOrganization(t, harness, "victim@example.com")
	attacker.connect()
	attacker.test()
	// Membership is not enough, the account must belong to the organization.
	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(attacker.tenant.ID).
		SetAccountID(victim.owner.ID).
		SetRole(tenantrole.User).
		ExecX(context.Background())

	browser := newSSOTestBrowser(t, harness)
	location := browser.signIn(attacker, ssoClaims("victim-subject", "victim@example.com"))
	requireSSONotice(t, location, auth.SSONoticeNoAccount)
	browser.requireSignedOut()
}

func TestSSONeverCreatesAccounts(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	accountCount := harness.mainDB.ReadWriteConn.Account.Query().CountX(context.Background())

	browser := newSSOTestBrowser(t, harness)
	location := browser.signIn(organization, ssoClaims("stranger-subject", "stranger@example.com"))
	requireSSONotice(t, location, auth.SSONoticeNoAccount)
	browser.requireSignedOut()
	if got := harness.mainDB.ReadWriteConn.Account.Query().CountX(context.Background()); got != accountCount {
		t.Fatalf("account count changed from %d to %d", accountCount, got)
	}
}

// Providers can give an email to another person, so it only counts until the account is linked.
func TestSSOAccountStaysLinkedToProviderSubject(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	userAccount := organization.addUser("user@example.com", tenantrole.User)
	tenantDB, _ := harness.tenantDBs.Load(organization.tenant.ID)
	tenantDB.ReadWriteConn.User.Create().
		SetAccountID(userAccount.ID).
		SetRole(tenantrole.User).
		SetEmail(userAccount.Email).
		SetFirstName("Test").
		SetLastName("User").
		ExecX(context.Background())
	organization.connect()
	organization.test()
	signIn := func(subject, email string) string {
		return newSSOTestBrowser(t, harness).signIn(organization, ssoClaims(subject, email))
	}

	requireSSODashboard(t, signIn("user-subject", "user@example.com"))
	requireSSODashboard(t, signIn("user-subject", "renamed@example.com"))
	requireSSONotice(t, signIn("new-subject", "user@example.com"), auth.SSONoticeAccountLinked)

	userx := tenantDB.ReadWriteConn.User.Query().
		Where(user.AccountID(userAccount.ID)).
		OnlyX(context.Background())
	requireSSOStatus(t, organization.command(
		harness.actions.ManageTenantUsers.ResetSSOLinkCmd.Endpoint(),
		url.Values{"UserID": {userx.PublicID.String()}},
	), http.StatusOK)
	requireSSODashboard(t, signIn("new-subject", "user@example.com"))
}

func TestSSORejectsEmailsTheProviderReportsAsUnverified(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.addUser("user@example.com", tenantrole.User)
	organization.connect()
	organization.test()

	organization.provider.userInfo = ssoClaims("user-subject", "user@example.com")
	for _, claim := range []string{"email_verified", "xms_edov"} {
		for source, claims := range map[string]map[string]any{
			"ID token": ssoClaims("user-subject", "user@example.com"),
			// The email then comes from the user info.
			"ID token without email": {"sub": "user-subject"},
		} {
			claims[claim] = false
			browser := newSSOTestBrowser(t, harness)
			location := browser.signIn(organization, claims)
			if !strings.HasSuffix(location, auth.SSONoticeEmailUnverified.URL("")) {
				t.Errorf("%s in %s: got location %q", claim, source, location)
			}
			browser.requireSignedOut()
		}
	}
}

func TestSSOCallbackAcceptsOnlyTheAttemptOfThisBrowserAndOrganization(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	other := newSSOTestOrganization(t, harness, "other@example.com")
	for _, organizationx := range []*ssoTestOrganization{organization, other} {
		organizationx.connect()
		organizationx.test()
	}
	claims := ssoClaims("owner-subject", "owner@example.com")

	for name, changeCallback := range map[string]func(browser *ssoTestBrowser, callback string) string{
		"other state": func(_ *ssoTestBrowser, callback string) string {
			return callback + "x"
		},
		"other browser": func(browser *ssoTestBrowser, callback string) string {
			clear(browser.cookies)
			return callback
		},
		"other organization": func(_ *ssoTestBrowser, callback string) string {
			return strings.Replace(callback, organization.id, other.id, 1)
		},
		"provider error": func(_ *ssoTestBrowser, callback string) string {
			return strings.Replace(callback, "code=", "error=access_denied&ignored=", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			browser := newSSOTestBrowser(t, harness)
			callback := organization.provider.authorize(browser.start(organization), claims)
			location := browser.get(changeCallback(browser, callback)).Header().Get("Location")
			requireSSONotice(t, location, auth.SSONoticeFailed)
			browser.requireSignedOut()
		})
	}

	t.Run("other nonce", func(t *testing.T) {
		browser := newSSOTestBrowser(t, harness)
		replayed := ssoClaims("owner-subject", "owner@example.com")
		replayed["nonce"] = "nonce-of-another-sign-in"
		requireSSONotice(t, browser.signIn(organization, replayed), auth.SSONoticeFailed)
		browser.requireSignedOut()
	})

	t.Run("used callback", func(t *testing.T) {
		browser := newSSOTestBrowser(t, harness)
		callback := organization.provider.authorize(browser.start(organization), claims)
		requireSSODashboard(t, browser.get(callback).Header().Get("Location"))
		delete(browser.cookies, cookiex.SessionCookieName())
		requireSSONotice(t, browser.get(callback).Header().Get("Location"), auth.SSONoticeFailed)
		browser.requireSignedOut()
	})
}

func TestSSOTestRejectsAnotherUserOfTheProvider(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.addUser("user@example.com", tenantrole.User)
	organization.connect()

	location := organization.browser.signIn(organization, ssoClaims("user-subject", "user@example.com"))
	requireSSONotice(t, location, auth.SSONoticeOtherAccount)
	if organization.connection().VerifiedAt != nil || organization.identityCount() != 0 {
		t.Fatal("expected the failed test to change nothing")
	}
}

// A subject is only unique for one issuer and client ID.
func TestSSOChangedProviderRemovesSubjectsSessionsAndTest(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	organization.enableOwnerPasskey()
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	organization.addUser("user@example.com", tenantrole.User)
	userBrowser := newSSOTestBrowser(t, harness)
	requireSSODashboard(t, userBrowser.signIn(organization, ssoClaims("user-subject", "user@example.com")))

	requireSSOStatus(t, organization.save(organization.provider.issuer(), ssoTestClientID, "new-secret"), http.StatusOK)
	connection := organization.connection()
	if connection.VerifiedAt == nil || !connection.IsRequired || organization.identityCount() != 2 {
		t.Fatal("expected a new secret to keep links, test and requirement")
	}

	requireSSOStatus(t, organization.save(organization.provider.issuer(), "other-client", "new-secret"), http.StatusOK)
	connection = organization.connection()
	if connection.VerifiedAt != nil || !connection.IsRequired {
		t.Fatalf("expected another client ID to need a new test, got %+v", connection)
	}
	for _, identity := range connection.QueryIdentities().AllX(context.Background()) {
		if identity.Subject != nil {
			t.Fatalf("expected the users of the replaced provider to be forgotten, got %q", *identity.Subject)
		}
	}
	if location := userBrowser.get(route.Dashboard()).Header().Get("Location"); location != "/" {
		t.Fatalf("expected users of the replaced provider to be signed out, got %q", location)
	}

	// Only owners get in until the new provider is tested, so they have to see it and a way out.
	settings := organization.browser.get(route.OrganizationSettings(organization.id)).Body.String()
	for _, want := range []string{"Only owners can sign in until you have tested", "Test connection", "Make SSO optional"} {
		if !strings.Contains(settings, want) {
			t.Fatalf("expected %q on the settings page", want)
		}
	}
	requireSSOStatus(t, organization.require("false"), http.StatusOK)
	if organization.connection().IsRequired {
		t.Fatal("expected the requirement to end without a test")
	}
}

// Otherwise an owner could change the issuer to have the stored secret sent to another server.
func TestSavingSSOConnectionNeedsClientSecret(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	requireSSORejected := func() {
		t.Helper()
		rr := organization.save("https://other.example.com", ssoTestClientID, "")
		if rr.Code < http.StatusBadRequest || rr.Code >= http.StatusInternalServerError {
			t.Fatalf("status = %d, want a client error", rr.Code)
		}
	}
	requireSSORejected()
	organization.connect()
	requireSSORejected()
	if got := organization.connection().Issuer; got != organization.provider.issuer() {
		t.Fatalf("issuer changed to %q", got)
	}
}

func TestRequiringSSONeedsTestedConnectionAndOwnerPasskey(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	requireSSOStatus(t, organization.require("true"), http.StatusBadRequest)
	organization.connect()
	organization.enableOwnerPasskey()
	requireSSOStatus(t, organization.require("true"), http.StatusBadRequest)

	organization.test()
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(organization.owner.ID).
		SetPasskeyLoginEnabled(false).
		ExecX(context.Background())
	requireSSOStatus(t, organization.require("true"), http.StatusBadRequest)

	organization.enableOwnerPasskey()
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	requireSSOStatus(t, organization.require("false"), http.StatusOK)
}

func TestRequiredSSOBlocksOtherSignInMethodsExceptForOwners(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	userAccount := organization.addUser("user@example.com", tenantrole.User)
	setAccountPasswordForTest(t, harness, organization.owner.ID, "supersecret")
	organization.connect()
	organization.test()
	organization.enableOwnerPasskey()

	ctx := context.Background()
	ssoBrowser := newSSOTestBrowser(t, harness)
	requireSSODashboard(t, ssoBrowser.signIn(organization, ssoClaims("user-subject", "user@example.com")))
	createSessionForAccountForRulesTest(t, harness, userAccount.ID)
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	sessions := harness.mainDB.ReadWriteConn.Session.Query().Where(session.AccountID(userAccount.ID)).AllX(ctx)
	if len(sessions) != 1 || !sessions[0].IsSSOSession {
		t.Fatalf("expected only the SSO session to remain, got %+v", sessions)
	}
	// The owner who turned it on stays signed in.
	requireSSOStatus(t, organization.browser.get(route.OrganizationSettings(organization.id)), http.StatusOK)

	salt, ok := accountutil.RandomSalt()
	if !ok {
		t.Fatal("could not generate salt")
	}
	for _, accountID := range []int64{organization.owner.ID, userAccount.ID} {
		harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountID).
			SetPasskeyLoginEnabled(true).
			SetPasskeyRecoveryCodeSalt(salt).
			SetPasskeyRecoveryCodeHashes([]string{accountutil.PasswordHash("ABCDEFGHIJKL", salt)}).
			ExecX(ctx)
	}
	backupCodeSignIn := func(email string) (*ssoTestBrowser, *httptest.ResponseRecorder) {
		browser := newSSOTestBrowser(t, harness)
		return browser, browser.post("/-/auth/passkey-recovery-sign-in-cmd", "/", url.Values{
			"Email":      {email},
			"BackupCode": {"ABCDEFGHIJKL"},
		})
	}
	browser, response := backupCodeSignIn("user@example.com")
	requireSSOStatus(t, response, http.StatusForbidden)
	browser.requireSignedOut()
	_, response = backupCodeSignIn("owner@example.com")
	requireSSOStatus(t, response, http.StatusOK)

	// Passwords, also of owners, no longer work. Passkey accounts cannot use them anyway.
	harness.mainDB.ReadWriteConn.Account.Update().SetPasskeyLoginEnabled(false).ExecX(ctx)
	passwordSignIn := func(email string) (*ssoTestBrowser, *httptest.ResponseRecorder) {
		browser := newSSOTestBrowser(t, harness)
		return browser, browser.post("/-/auth/sign-in-cmd", "/", url.Values{
			"Email":    {email},
			"Password": {"supersecret"},
		})
	}
	for _, email := range []string{"owner@example.com", "user@example.com"} {
		browser, response := passwordSignIn(email)
		requireSSOStatus(t, response, http.StatusForbidden)
		browser.requireSignedOut()
	}

	requireSSOStatus(t, organization.require("false"), http.StatusOK)
	_, response = passwordSignIn("owner@example.com")
	requireSSOStatus(t, response, http.StatusOK)
}

func TestRequiredSSOSendsNoPasswords(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.addUser("user@example.com", tenantrole.User)
	organization.connect()
	organization.test()
	organization.enableOwnerPasskey()
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	ctx := context.Background()
	mailCount := harness.mainDB.ReadWriteConn.Mail.Query().CountX(ctx)

	reset := newSSOTestBrowser(t, harness).post("/-/auth/reset-password-cmd", "/", url.Values{
		"Email": {"user@example.com"},
	})
	requireSSOStatus(t, reset, http.StatusOK)
	if !strings.Contains(reset.Body.String(), "If an account with this email exists") {
		t.Fatalf("expected the generic confirmation, got %s", reset.Body.String())
	}
	if got := harness.mainDB.ReadWriteConn.Mail.Query().CountX(ctx); got != mailCount {
		t.Fatalf("expected no reset mail, got %d", got-mailCount)
	}

	requireSSOStatus(t, organization.browser.post(
		harness.actions.ManageTenantUsers.CreateUserCmd.Endpoint(),
		route.ManageUsersOfTenant(organization.id),
		url.Values{
			"Role":      {tenantrole.User.String()},
			"Email":     {"new@example.com"},
			"FirstName": {"New"},
			"LastName":  {"User"},
			"Language":  {"English"},
		},
	), http.StatusOK)
	newAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText("new@example.com"))).
		OnlyX(ctx)
	if newAccount.TemporaryPasswordHash != "" || newAccount.PasswordHash != "" {
		t.Fatal("expected account without password")
	}
	invitation := harness.mainDB.ReadWriteConn.Mail.Query().
		Where(mail.ReceiverID(newAccount.ID)).
		OnlyX(ctx)
	if !strings.Contains(invitation.Body, ssoTestOrigin+route.OrganizationSignInPage(organization.id)) ||
		strings.Contains(strings.ToLower(invitation.Body), "password") {
		t.Fatalf("expected invitation with SSO link and without password, got %s", invitation.Body)
	}
	requireSSODashboard(t, newSSOTestBrowser(t, harness).signIn(organization, ssoClaims("new-subject", "new@example.com")))
}

// createUser creates a user with the user management.
func (qq *ssoTestOrganization) createUser(email string, role tenantrole.TenantRole) {
	qq.browser.t.Helper()
	requireSSOStatus(qq.browser.t, qq.browser.post(
		qq.harness.actions.ManageTenantUsers.CreateUserCmd.Endpoint(),
		route.ManageUsersOfTenant(qq.id),
		url.Values{
			"Role":      {role.String()},
			"Email":     {email},
			"FirstName": {"Invited"},
			"LastName":  {"User"},
			"Language":  {"English"},
		},
	), http.StatusOK)
}

// invite creates a user and signs them in with SSO.
func (qq *ssoTestOrganization) invite(email string, role tenantrole.TenantRole) *ssoTestBrowser {
	qq.browser.t.Helper()
	qq.createUser(email, role)
	browser := newSSOTestBrowser(qq.browser.t, qq.harness)
	requireSSODashboard(qq.browser.t, browser.signIn(qq, ssoClaims(email, email)))
	return browser
}

func (qq *ssoTestOrganization) userID(email string) string {
	qq.browser.t.Helper()
	tenantDB, _ := qq.harness.tenantDBs.Load(qq.tenant.ID)
	return tenantDB.ReadWriteConn.User.Query().
		Where(user.Email(entx.NewCIText(email))).
		OnlyX(context.Background()).
		PublicID.String()
}

// Without an owner with a passkey, a provider failure would lock the organization out.
func TestRequiredSSOKeepsAnOwnerWithPasskey(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	organization.enableOwnerPasskey()
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	second := organization.invite("second@example.com", tenantrole.Owner)
	deleteOwner := func() *httptest.ResponseRecorder {
		return second.post(
			harness.actions.ManageTenantUsers.DeleteUserCmd.Endpoint(),
			route.ManageUsersOfTenant(organization.id),
			url.Values{"UserID": {organization.userID("owner@example.com")}},
		)
	}

	requireSSOStatus(t, deleteOwner(), http.StatusConflict)
	harness.mainDB.ReadWriteConn.Account.Update().
		Where(account.EmailEQ(entx.NewCIText("second@example.com"))).
		SetPasskeyLoginEnabled(true).
		ExecX(context.Background())
	requireSSOStatus(t, deleteOwner(), http.StatusOK)
}

func TestRemovedSSOConnectionEndsSessionsWhoseLinkIsGone(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	second := organization.invite("second@example.com", tenantrole.Owner)
	// The second owner keeps the current session, but not the link.
	requireSSOStatus(t, second.post(
		harness.actions.Dashboard.SaveSSOConnectionCmd.Endpoint(),
		route.OrganizationSettings(organization.id),
		url.Values{
			"Issuer":       {organization.provider.issuer()},
			"ClientID":     {"other-client"},
			"ClientSecret": {ssoTestClientSecret},
		},
	), http.StatusOK)
	requireSSOSignedIn(t, second)

	requireSSOStatus(t, organization.command(
		harness.actions.Dashboard.DeleteSSOConnectionCmd.Endpoint(),
		nil,
	), http.StatusOK)
	if location := second.get(route.Dashboard()).Header().Get("Location"); location != "/" {
		t.Fatalf("expected the SSO session to end, got %q", location)
	}
}

func TestOwnerCanResetOwnSSOLink(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	list := organization.browser.post(
		harness.actions.ManageTenantUsers.UserListPartial.Endpoint(),
		route.ManageUsersOfTenant(organization.id),
		nil,
	)
	requireSSOStatus(t, list, http.StatusOK)
	if !strings.Contains(list.Body.String(), "Reset SSO link") {
		t.Fatal("expected the reset for the owner's own user")
	}
	if strings.Contains(list.Body.String(), harness.actions.ManageTenantUsers.DeleteUserCmd.Endpoint()) {
		t.Fatal("owners must not delete themselves")
	}
}

func TestRequiredSSOOffersPasskeysOnlyToOwners(t *testing.T) {
	harness := newSSOTestHarness(t)
	harness.router.RegisterPage(route.AccountRoute(), harness.actions.Dashboard.AccountPage.Handler)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	organization.enableOwnerPasskey()
	organization.addUser("user@example.com", tenantrole.User)
	member := newSSOTestBrowser(t, harness)
	member.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
		t,
		harness,
		organization.accountByEmail("user@example.com").ID,
	)
	requireOffer := func(browser *ssoTestBrowser, want bool) {
		t.Helper()
		page := browser.get(route.Account())
		requireSSOStatus(t, page, http.StatusOK)
		if got := strings.Contains(page.Body.String(), "Register passkey"); got != want {
			t.Fatalf("passkey offered = %t, want %t", got, want)
		}
	}

	requireOffer(member, true)
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	member = newSSOTestBrowser(t, harness)
	requireSSODashboard(t, member.signIn(organization, ssoClaims("user-subject", "user@example.com")))
	requireOffer(member, false)
	requireOffer(organization.browser, true)
}

func TestSSOSignInCmdLeadsToTheOwningOrganization(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	signUpAccount(t, harness, "without-sso@example.com")
	organization.connect()
	signIn := func(email string) *httptest.ResponseRecorder {
		return newSSOTestBrowser(t, harness).post(
			harness.actions.Auth.SSOSignInCmd.Endpoint(),
			"/",
			url.Values{"Email": {email}},
		)
	}

	// not tested yet
	requireSSOStatus(t, signIn("owner@example.com"), http.StatusBadRequest)
	organization.test()
	response := signIn("owner@example.com")
	requireSSOStatus(t, response, http.StatusOK)
	if got := response.Header().Get("HX-Redirect"); got != route.SSOSignIn(organization.id) {
		t.Fatalf("HX-Redirect = %q", got)
	}
	requireSSOStatus(t, signIn("without-sso@example.com"), http.StatusBadRequest)
	requireSSOStatus(t, signIn("unknown@example.com"), http.StatusBadRequest)
}

func TestSSODialogsOpenWithTheirFields(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()

	signInDialog := harness.actions.Auth.SSOSignInCmd.ModalLinkAttrs(harness.actions.Auth.SSOSignInCmd.Data(""), "")
	settingsCmd := harness.actions.Dashboard.SaveSSOConnectionCmd
	settingsDialog := settingsCmd.ModalLinkAttrs(settingsCmd.Data(organization.provider.issuer(), ssoTestClientID), "")

	visitor := newSSOTestBrowser(t, harness)
	signInPage := visitor.get("/")
	requireSSOStatus(t, signInPage, http.StatusOK)
	if !strings.Contains(signInPage.Body.String(), "Sign in with SSO") {
		t.Fatal("expected SSO button on the sign-in page")
	}
	response := visitor.post(signInDialog.HxPost, "/", url.Values{})
	requireSSOStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `name="Email"`) {
		t.Fatalf("expected email field, got %s", response.Body.String())
	}

	response = organization.command(settingsDialog.HxPost, url.Values{
		"Issuer":   {organization.provider.issuer()},
		"ClientID": {ssoTestClientID},
	})
	requireSSOStatus(t, response, http.StatusOK)
	for _, text := range []string{
		`name="Issuer"`,
		`name="ClientID"`,
		`name="ClientSecret"`,
		`type="password"`,
		organization.provider.issuer(),
		"Client ID",
	} {
		if !strings.Contains(response.Body.String(), text) {
			t.Errorf("expected dialog to contain %q", text)
		}
	}
	if input := regexp.MustCompile(`<input[^>]*name="ClientID"[^>]*>`).FindString(response.Body.String()); input == "" ||
		strings.Contains(input, "hidden") {
		t.Errorf("expected visible client ID field, got %q", input)
	}
	if strings.Contains(response.Body.String(), ssoTestClientSecret) {
		t.Error("the stored client secret must not be sent to the browser")
	}
}

func TestOnlyOwnersManageSSO(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	member := organization.addUser("user@example.com", tenantrole.User)
	organization.connect()
	organization.browser.cookies[cookiex.SessionCookieName()] =
		createSessionForAccountForRulesTest(t, harness, member.ID)

	dashboard := harness.actions.Dashboard
	requireSSOStatus(t, organization.save("https://idp.example.com", "client", "secret"), http.StatusForbidden)
	requireSSOStatus(t, organization.require("true"), http.StatusForbidden)
	requireSSOStatus(t, organization.command(dashboard.DeleteSSOConnectionCmd.Endpoint(), nil), http.StatusForbidden)
	requireSSOStatus(t, organization.command(
		harness.actions.ManageTenantUsers.ResetSSOLinkCmd.Endpoint(),
		url.Values{"UserID": {"any"}},
	), http.StatusForbidden)
	if got := organization.connection().Issuer; got != organization.provider.issuer() {
		t.Fatalf("issuer changed to %q", got)
	}
}

func TestDeletedSSOConnectionStopsSignIn(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	requireSSOStatus(t, organization.command(
		harness.actions.Dashboard.DeleteSSOConnectionCmd.Endpoint(),
		nil,
	), http.StatusOK)

	location := newSSOTestBrowser(t, harness).get(route.SSOSignIn(organization.id)).Header().Get("Location")
	requireSSONotice(t, location, auth.SSONoticeNotAvailable)
	if count := harness.mainDB.ReadWriteConn.SSOIdentity.Query().CountX(context.Background()); count != 0 {
		t.Fatalf("expected no links, got %d", count)
	}
}

// Organizations of the hosted service must not reach its internal network.
func TestSaaSModeRejectsLocalSSOProviders(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", ssoTestOrigin)
	harness := newActionTestHarnessWithSaaS(t, true)
	harness.router.RegisterPage(
		route.OrganizationSettingsRoute(),
		harness.actions.Dashboard.OrganizationSettingsPage.Handler,
	)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	for _, issuer := range []string{
		organization.provider.issuer(),
		"https://localhost",
		"https://127.0.0.1",
		"http://idp.example.com",
	} {
		requireSSOStatus(t, organization.save(issuer, ssoTestClientID, ssoTestClientSecret), http.StatusBadRequest)
	}

	// Private addresses are checked when connecting, because names can resolve to them too.
	for _, issuer := range []string{"https://10.0.0.1", "https://169.254.169.254"} {
		requireSSOStatus(t, organization.save(issuer, ssoTestClientID, ssoTestClientSecret), http.StatusOK)
		location := organization.browser.get(route.SSOSignIn(organization.id)).Header().Get("Location")
		requireSSONotice(t, location, auth.SSONoticeProviderUnavailable)
	}
}
