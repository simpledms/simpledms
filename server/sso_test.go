package server

import (
	"bytes"
	"context"
	"fmt"
	"log"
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
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/accountutil"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/httpx"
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
	// nilableOwnerDevice is nil until enableOwnerPasskey.
	nilableOwnerDevice *passkeyTestDevice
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
	t.Setenv("SIMPLEDMS_LICENSE_KEY", businessTestLicense)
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
	if harness.infra.SystemConfig().IsSaaSModeEnabled() {
		tenantx = tenantx.Update().SetPlan(plan.Pro).SaveX(t.Context())
	}
	initTenantDB(t, harness, tenantx)
	setAccountPasswordForTest(t, harness, owner.ID, identityTestPassword)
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

// visit opens a page with the header browsers send for links of the site.
func (qq *ssoTestBrowser) visit(target, site string) *httptest.ResponseRecorder {
	qq.t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("Sec-Fetch-Site", site)
	return qq.do(req)
}

// start follows the link of the organization's sign-in page and returns the provider's page.
func (qq *ssoTestBrowser) start(organization *ssoTestOrganization) string {
	qq.t.Helper()
	location := qq.visit(route.SSOSignIn(organization.id), "same-origin").Header().Get("Location")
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
	return qq.browser.post(endpoint, route.OrganizationSettings(qq.id), qq.confirmed(form))
}

// confirmed adds the passkey or the password of the owner. SSO sessions ignore it.
func (qq *ssoTestOrganization) confirmed(form url.Values) url.Values {
	qq.browser.t.Helper()
	if qq.nilableOwnerDevice != nil {
		return confirmedFormWith(form, qq.nilableOwnerDevice.identityConfirmation())
	}
	return confirmedForm(form)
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
	qq.nilableOwnerDevice = storedPasskeyTestDevice(qq.browser.t, qq.harness, qq.owner.ID)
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

// Without the page to return to, the check of an owner would become a test of the connection.
func TestSSOSessionCheckOfLongURLReturnsToThePageWithoutQuery(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	browser.setCheckDueSince(time.Second)
	location := browser.get(route.Account() + "?q=" + strings.Repeat("a", 1500)).Header().Get("Location")
	if want := route.SSOSessionCheck(organization.id, route.Account()); location != want {
		t.Fatalf("expected the session check %q, got %q", want, location)
	}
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
	// The upload would look finished if the page only reloaded.
	upload := browser.post(actions.Browse.UploadFileCmd.Endpoint(), route.Dashboard(), nil)
	requireSSOStatus(t, upload, http.StatusUnauthorized)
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

	visitor := newSSOTestBrowser(t, harness)
	// Browsers send "none" for links in emails and other applications.
	for _, site := range []string{"cross-site", "same-site", "none"} {
		location := visitor.visit(route.SSOSignIn(organization.id), site).Header().Get("Location")
		if location != route.OrganizationSignInPage(organization.id) {
			t.Fatalf("%s: expected the organization's page, got %q", site, location)
		}
	}
	page := visitor.visit(route.OrganizationSignInPage(organization.id), "cross-site").Body.String()
	if !strings.Contains(page, "Sign in to «"+organization.tenant.Name+"»") ||
		!strings.Contains(page, `href="`+route.SSOSignIn(organization.id)+`"`) {
		t.Fatalf("expected a page that names the organization, got %s", page)
	}
	// The page's button and the shared sign-in page lead directly to the provider.
	visitor.start(organization)

	// Without HTTPS and in older browsers only the referrer tells where the link was.
	for referrer, isOwnSite := range map[string]bool{
		ssoTestOrigin + route.OrganizationSignInPage(organization.id): true,
		"":                               false,
		"https://evil.example/":          false,
		ssoTestOrigin + ".evil.example/": false,
	} {
		req := httptest.NewRequest(http.MethodGet, route.SSOSignIn(organization.id), nil)
		req.Header.Set("Referer", referrer)
		location := visitor.do(req).Header().Get("Location")
		if got := strings.HasPrefix(location, organization.provider.issuer()); got != isOwnSite {
			t.Errorf("referrer %q leads to %q", referrer, location)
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

// A redirect would start the next check, so the user sees the reason on a page of its own.
func TestTooManySSOSessionChecksShowErrorPageInTheUsersLanguage(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	organization.harness.mainDB.ReadWriteConn.Account.
		UpdateOneID(organization.accountByEmail("user@example.com").ID).
		SetLanguage(language.German).
		ExecX(context.Background())
	check := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, route.SSOSessionCheck(organization.id, route.Account()), nil)
		req.Header.Set("Accept", "text/html")
		return browser.do(req)
	}

	for range ssoRateLimit {
		requireSSOStatus(t, check(), http.StatusSeeOther)
	}
	rr := check()
	requireSSOStatus(t, rr, http.StatusTooManyRequests)
	if body := rr.Body.String(); !strings.Contains(body, "<!DOCTYPE html>") ||
		!strings.Contains(body, "Zu viele Anmeldeversuche") {
		t.Fatalf("expected a German error page, got %q", body)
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

// The provider has already accepted the code when the keys are loaded.
func TestUnreachableProviderKeysPostponeSSOSessionCheck(t *testing.T) {
	for status, isPostponed := range map[int]bool{
		http.StatusServiceUnavailable: true,
		http.StatusNotFound:           false,
	} {
		organization, browser := newSSOCheckTest(t)
		browser.setCheckDueSince(time.Second)
		callback := organization.provider.authorize(
			browser.startCheck(organization, route.Account()),
			ssoClaims("user@example.com", "user@example.com"),
		)
		organization.provider.keysStatus = status
		location := browser.get(callback).Header().Get("Location")
		if isPostponed {
			if location != route.Account() {
				t.Fatalf("%d: expected return to the page, got %q", status, location)
			}
			requireSSOStatus(t, browser.get(route.Account()), http.StatusOK)
			continue
		}
		requireSSONotice(t, location, auth.SSONoticeNotConfirmed)
		browser.requireSignedOut()
	}
}

// Users choose the code of a callback. A disabled user could otherwise send one that makes the
// provider or its firewall drop the connection, and stay signed in.
func TestDroppedTokenRequestDoesNotPostponeSSOSessionCheck(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	browser.setCheckDueSince(time.Second)
	providerPage, err := url.Parse(browser.startCheck(organization, route.Account()))
	if err != nil {
		t.Fatal(err)
	}
	organization.provider.dropsTokenRequests = true
	callback := route.SSOCallback(organization.id) + "?" + url.Values{
		"state": {providerPage.Query().Get("state")},
		"code":  {"chosen-by-the-user"},
	}.Encode()
	requireSSONotice(t, browser.get(callback).Header().Get("Location"), auth.SSONoticeNotConfirmed)
	browser.requireSignedOut()
}

// One client has a whole IPv6 network and could otherwise use up the limiter for everybody.
func TestOneIPv6NetworkCannotBlockSSOSignIns(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	for i := range 4100 {
		req := httptest.NewRequest(http.MethodGet, route.SSOCallback(organization.id)+"?state=unknown", nil)
		req.RemoteAddr = fmt.Sprintf("[2001:db8::%x]:1234", i+1)
		harness.router.ServeHTTP(httptest.NewRecorder(), req)
	}
	req := httptest.NewRequest(http.MethodGet, route.SSOSignIn(organization.id), nil)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.RemoteAddr = "198.51.100.7:1234"
	location := newSSOTestBrowser(t, harness).do(req).Header().Get("Location")
	if !strings.HasPrefix(location, organization.provider.issuer()) {
		t.Fatalf("expected a visitor from elsewhere to get to the provider, got %q", location)
	}
}

// Visitors can come from any number of networks.
func TestVisitorsCannotBlockSSOSessionChecks(t *testing.T) {
	organization, browser := newSSOCheckTest(t)
	for i := range 4100 {
		req := httptest.NewRequest(http.MethodGet, route.SSOCallback(organization.id)+"?state=unknown", nil)
		req.RemoteAddr = fmt.Sprintf("[2001:db8:0:%x::1]:1234", i+1)
		organization.harness.router.ServeHTTP(httptest.NewRecorder(), req)
	}
	browser.setCheckDueSince(time.Second)
	callback := organization.provider.authorize(
		browser.startCheck(organization, route.Account()),
		ssoClaims("user@example.com", "user@example.com"),
	)
	if location := browser.get(callback).Header().Get("Location"); location != route.Account() {
		t.Fatalf("expected return to the page, got %q", location)
	}
}

// Only the provider of a paid organization can sign in a hosted user. Admins
// and supporters have access beyond that organization.
func TestSSOSessionRequiresEligiblePlanAndRole(t *testing.T) {
	harness := newSSOTestHarness(t)
	for _, test := range []struct {
		role              mainrole.MainRole
		plan              plan.Plan
		isSaaSModeEnabled bool
		isAllowed         bool
	}{
		{mainrole.User, plan.Trial, true, false},
		{mainrole.User, plan.Unknown, true, false},
		{mainrole.User, plan.Pro, true, true},
		{mainrole.User, plan.Unlimited, true, true},
		{mainrole.Supporter, plan.Pro, true, false},
		{mainrole.Admin, plan.Pro, true, false},
		{mainrole.Admin, plan.Trial, false, true},
	} {
		t.Run(fmt.Sprintf("%s %s saas=%t", test.role, test.plan, test.isSaaSModeEnabled), func(t *testing.T) {
			email := fmt.Sprintf("%s-%d-%t@example.com", strings.ToLower(test.role.String()), test.plan, test.isSaaSModeEnabled)
			accountx, tenantx := signUpAccount(t, harness, email)
			tenantx.Update().SetPlan(test.plan).ExecX(t.Context())
			accountx = accountx.Update().SetRole(test.role).SaveX(context.Background())
			mainTx, err := harness.mainDB.Tx(context.Background(), false)
			if err != nil {
				t.Fatal(err)
			}
			defer rollbackResponseTransaction(mainTx)
			accountx = mainTx.Account.GetX(context.Background(), accountx.ID)

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			rr := httptest.NewRecorder()
			err = auth.CreateSSOSession(
				httpx.NewResponseWriter(rr),
				httpx.NewRequest(req),
				harness.router.newVisitorContext(req, mainTx),
				accountx,
				test.isSaaSModeEnabled,
				false,
			)
			if isAllowed := err == nil; isAllowed != test.isAllowed {
				t.Fatalf("CreateSSOSession() error = %v, want allowed = %t", err, test.isAllowed)
			}
			if hasCookie := len(rr.Result().Cookies()) > 0; hasCookie != test.isAllowed {
				t.Fatalf("session cookie sent = %t, want %t", hasCookie, test.isAllowed)
			}
		})
	}
}

// An account can get the role while it is signed in with SSO.
func TestSaaSModeEndsSSOSessionsOfNewAdmins(t *testing.T) {
	harness := newActionTestHarnessWithSaaS(t, true)
	harness.router.RegisterPage(route.AccountRoute(), harness.actions.Dashboard.AccountPage.Handler)
	for _, isSSOSession := range []bool{true, false} {
		accountx, tenantx := signUpAccount(t, harness, fmt.Sprintf("sso-%t@example.com", isSSOSession))
		tenantx.Update().SetPlan(plan.Pro).ExecX(t.Context())
		browser := newSSOTestBrowser(t, harness)
		browser.cookies[cookiex.SessionCookieName()] = accountx.Email.String()
		harness.mainDB.ReadWriteConn.Session.Create().
			SetValue(sessionmodel.HashValue(accountx.Email.String())).
			SetAccountID(accountx.ID).
			SetIsTemporarySession(false).
			SetIsSSOSession(isSSOSession).
			SetExpiresAt(time.Now().Add(time.Hour)).
			SetDeletableAt(time.Now().Add(time.Hour)).
			ExecX(context.Background())
		sessions := browser.session()
		requireSSOStatus(t, browser.get(route.Account()), http.StatusOK)

		accountx.Update().SetRole(mainrole.Admin).ExecX(context.Background())
		response := browser.get(route.Account())
		if !isSSOSession {
			requireSSOStatus(t, response, http.StatusOK)
			continue
		}
		if location := response.Header().Get("Location"); location != "/" {
			t.Fatalf("expected the sign-in page, got %q", location)
		}
		browser.requireSignedOut()
		if sessions.CountX(context.Background()) != 0 {
			t.Fatal("expected the session to be deleted")
		}
	}
}

// They cannot use SSO there, so an owner who requires it must not be able to lock them out.
func TestSaaSModeExemptsAdminsFromRequiredSSO(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", ssoTestOrigin)
	harness := newActionTestHarnessWithSaaS(t, true)
	enableMailsForTest(t, harness)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	requireSSOStatus(
		t,
		organization.save("https://idp.example.com", ssoTestClientID, ssoTestClientSecret),
		http.StatusOK,
	)
	organization.connection().Update().
		SetVerifiedAt(time.Now()).
		SetIsRequired(true).
		ExecX(context.Background())

	for role, isExempt := range map[mainrole.MainRole]bool{
		mainrole.User:      false,
		mainrole.Supporter: true,
		mainrole.Admin:     true,
	} {
		t.Run(role.String(), func(t *testing.T) {
			email := strings.ToLower(role.String()) + "@example.com"
			accountx := organization.addUser(email, tenantrole.User)
			accountx.Update().SetRole(role).ExecX(context.Background())
			visitor := newSSOTestBrowser(t, harness)

			signIn := visitor.post(harness.actions.Auth.SignInCmd.Endpoint(), "/", url.Values{
				"Email":    {email},
				"Password": {"supersecret"},
			})
			wantStatus := http.StatusForbidden
			if isExempt {
				wantStatus = http.StatusOK
			}
			requireSSOStatus(t, signIn, wantStatus)
			if _, isSignedIn := visitor.cookies[cookiex.SessionCookieName()]; isSignedIn != isExempt {
				t.Fatalf("signed in = %t, want %t", isSignedIn, isExempt)
			}

			reset := newSSOTestBrowser(t, harness).post(
				harness.actions.Auth.ResetPasswordCmd.Endpoint(),
				"/",
				url.Values{"Email": {email}},
			)
			requireSSOStatus(t, reset, http.StatusOK)
			hasTemporaryPassword := harness.mainDB.ReadWriteConn.Account.
				GetX(context.Background(), accountx.ID).TemporaryPasswordHash != ""
			if hasTemporaryPassword != isExempt {
				t.Fatalf("password was reset = %t, want %t", hasTemporaryPassword, isExempt)
			}
		})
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

// A provider can send the email in the ID token and report only in the user info that it is not
// verified.
func TestSSORejectsEmailsTheUserInfoReportsAsUnverified(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.addUser("user@example.com", tenantrole.User)
	organization.connect()
	organization.test()
	claims := ssoClaims("user-subject", "user@example.com")
	claims["name"] = "Ada Lovelace"
	organization.provider.userInfo = ssoClaims("user-subject", "user@example.com")
	organization.provider.userInfo["email_verified"] = false

	browser := newSSOTestBrowser(t, harness)
	requireSSONotice(t, browser.signIn(organization, claims), auth.SSONoticeEmailUnverified)
	browser.requireSignedOut()
}

// The user info could have said that the email is not verified.
func TestSSORejectsEmailsWithoutReadableUserInfo(t *testing.T) {
	for name, test := range map[string]struct {
		userInfo      map[string]any
		emailVerified any
		isAccepted    bool
	}{
		"readable":                 {userInfo: map[string]any{"sub": "user-subject"}, isAccepted: true},
		"too large":                {userInfo: map[string]any{"sub": "user-subject", "name": strings.Repeat("x", 1<<20)}},
		"wrong type":               {userInfo: map[string]any{"sub": "user-subject", "hd": 5}},
		"another user":             {userInfo: map[string]any{"sub": "other-subject"}},
		"verified in the ID token": {userInfo: map[string]any{"sub": "other-subject"}, emailVerified: true, isAccepted: true},
	} {
		harness := newSSOTestHarness(t)
		organization := newSSOTestOrganization(t, harness, "owner@example.com")
		organization.addUser("user@example.com", tenantrole.User)
		organization.connect()
		organization.test()
		organization.provider.userInfo = test.userInfo
		claims := ssoClaims("user-subject", "user@example.com")
		if test.emailVerified != nil {
			claims["email_verified"] = test.emailVerified
		}
		location := newSSOTestBrowser(t, harness).signIn(organization, claims)
		if got := location == route.Dashboard(); got != test.isAccepted {
			t.Errorf("%s: sign-in leads to %q", name, location)
		}
	}
}

// The provider of any organization could otherwise fill the disk.
func TestSSOLogsOnlyTheStartOfProviderErrors(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	visitor := newSSOTestBrowser(t, harness)
	callback := organization.provider.authorize(visitor.start(organization), ssoClaims("a", "a@example.com"))
	organization.provider.invalidKeys = strings.Repeat("\x01", 1<<20)

	var logged bytes.Buffer
	output := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(output)
	visitor.get(callback)
	organization.provider.keysStatus = http.StatusBadRequest
	visitor.signIn(organization, ssoClaims("a", "a@example.com"))
	visitor.get(route.SSOCallback(organization.id) + "?error=private-callback-detail" + strings.Repeat("x", 1<<19))
	if strings.Contains(logged.String(), "private-callback-detail") {
		t.Error("the sign-in log contains the callback error parameter")
	}
	if !strings.Contains(logged.String(), "sso ID token rejected") {
		t.Fatal("missing sign-in rejection in the log")
	}
	if strings.Contains(logged.String(), "not available") {
		t.Error("the sign-in log contains the provider's response body")
	}
	if logged.Len() > 1<<16 {
		t.Fatalf("expected short log entries, got %d bytes", logged.Len())
	}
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

// Somebody could plant the cookie, for example from another subdomain with insecure cookies.
func TestSSOCallbackNeverLeavesTheSite(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()

	for returnPath, want := range map[string]string{
		"https://evil.example/": route.Dashboard(),
		"//evil.example/":       route.Dashboard(),
		route.Account():         route.Account(),
	} {
		browser := newSSOTestBrowser(t, harness)
		callback := organization.provider.authorize(
			browser.start(organization),
			ssoClaims("owner-subject", "owner@example.com"),
		)
		for name, value := range browser.cookies {
			attempt, err := sso.ParseSignInAttempt(value)
			if err != nil {
				t.Fatal(err)
			}
			attempt.ReturnPath = returnPath
			browser.cookies[name], err = attempt.Encode()
			if err != nil {
				t.Fatal(err)
			}
		}
		if location := browser.get(callback).Header().Get("Location"); location != want {
			t.Errorf("%q: callback leads to %q, want %q", returnPath, location, want)
		}
	}
}

// follow opens a page and the pages it redirects to.
func (qq *ssoTestBrowser) follow(target string) *httptest.ResponseRecorder {
	qq.t.Helper()
	for range 5 {
		response := qq.get(target)
		target = response.Header().Get("Location")
		if target == "" {
			return response
		}
	}
	qq.t.Fatalf("too many redirects, the last one to %q", target)
	return nil
}

// Signed-in users pass through the sign-in page and the dashboard to their organization's page.
func TestSSONoticesReachSignedInUsers(t *testing.T) {
	harness := newSSOTestHarness(t)
	harness.router.RegisterPage(route.SpacesRoute(), harness.actions.Dashboard.OrganizationPage.Handler)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.createUser("user@example.com", tenantrole.User)
	organization.connect()
	organization.test()
	browser := newSSOTestBrowser(t, harness)
	requireSSODashboard(t, browser.signIn(organization, ssoClaims("user-subject", "user@example.com")))
	requireNotice := func(target, text string) {
		t.Helper()
		response := browser.follow(target)
		requireSSOStatus(t, response, http.StatusOK)
		if !strings.Contains(response.Body.String(), text) {
			t.Errorf("expected %q to lead to a page with the notice %q", target, text)
		}
	}
	failedCallback := route.SSOCallback(organization.id) + "?state=unknown"

	requireNotice(route.SSOSignIn("unknown"), "SSO is not available for this organization.")
	requireNotice(failedCallback, "SSO sign-in failed.")

	req := httptest.NewRequest(http.MethodGet, auth.SSONoticeFailed.URL(route.Dashboard()), nil)
	req.Header.Set("HX-Request", "true")
	want := auth.SSONoticeFailed.URL(route.SpacesRoot(organization.id))
	if got := browser.do(req).Header().Get("HX-Redirect"); got != want {
		t.Errorf("HX-Redirect = %q, want %q", got, want)
	}
	// Only known notices are passed on.
	if got := browser.get("/?sso=unknown&q=a").Header().Get("Location"); got != route.Dashboard() {
		t.Errorf("unknown notice leads to %q, want %q", got, route.Dashboard())
	}

	// Users who must set up a passkey first stay on the dashboard.
	organization.createUser("other@example.com", tenantrole.User)
	other := organization.accountByEmail("other@example.com")
	harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(organization.tenant.ID).
		SetPasskeyAuthEnforced(true).
		ExecX(context.Background())
	browser = newSSOTestBrowser(t, harness)
	browser.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(t, harness, other.ID)
	requireNotice(failedCallback, "SSO sign-in failed.")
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
	organization.nilableOwnerDevice = nil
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

	passwordSignIn := func(email string) (*ssoTestBrowser, *httptest.ResponseRecorder) {
		browser := newSSOTestBrowser(t, harness)
		return browser, browser.post("/-/auth/sign-in-cmd", "/", url.Values{
			"Email":    {email},
			"Password": {"supersecret"},
		})
	}
	// Only owners are sent to their passkey, because nobody else can use one.
	for email, hint := range map[string]string{
		"owner@example.com": "Passkey sign-in is required for this account.",
		"user@example.com":  "Please sign in with SSO.",
	} {
		_, response := passwordSignIn(email)
		if !strings.Contains(response.Body.String(), hint) {
			t.Errorf("%s does not get the hint %q: %s", email, hint, response.Body)
		}
	}

	// Passwords, also of owners, no longer work. Passkey accounts cannot use them anyway.
	harness.mainDB.ReadWriteConn.Account.Update().SetPasskeyLoginEnabled(false).ExecX(ctx)
	organization.nilableOwnerDevice = nil
	for _, email := range []string{"owner@example.com", "user@example.com"} {
		browser, response := passwordSignIn(email)
		requireSSOStatus(t, response, http.StatusForbidden)
		browser.requireSignedOut()
	}

	requireSSOStatus(t, organization.require("false"), http.StatusOK)
	_, response = passwordSignIn("owner@example.com")
	requireSSOStatus(t, response, http.StatusOK)
}

// A former owner may still have a session with a passkey, which the provider never checks.
func TestFormerOwnerKeepsOnlySSOSessions(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.createUser("second@example.com", tenantrole.Owner)
	second := organization.accountByEmail("second@example.com")
	changeRole := func(role tenantrole.TenantRole) {
		t.Helper()
		requireSSOStatus(t, organization.browser.post(
			harness.actions.ManageTenantUsers.EditUserCmd.Endpoint(),
			route.ManageUsersOfTenant(organization.id),
			organization.confirmed(url.Values{
				"UserID":    {organization.userID("second@example.com")},
				"Role":      {role.String()},
				"FirstName": {"Second"},
				"LastName":  {"Owner"},
			}),
		), http.StatusOK)
	}
	passkeyBrowser := newSSOTestBrowser(t, harness)
	passkeyBrowser.cookies[cookiex.SessionCookieName()] =
		createSessionForAccountForRulesTest(t, harness, second.ID)

	// Without SSO, a new role does not sign anybody out.
	changeRole(tenantrole.User)
	requireSSOSignedIn(t, passkeyBrowser)
	changeRole(tenantrole.Owner)

	organization.connect()
	organization.test()
	organization.enableOwnerPasskey()
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	ssoBrowser := newSSOTestBrowser(t, harness)
	requireSSODashboard(t, ssoBrowser.signIn(organization, ssoClaims("second", "second@example.com")))
	// Requiring SSO signed the owner out, but owners may use their passkey again.
	createSessionForAccountForRulesTest(t, harness, second.ID)

	changeRole(tenantrole.User)
	requireSSOSignedIn(t, ssoBrowser)
	sessions := harness.mainDB.ReadWriteConn.Session.Query().
		Where(session.AccountID(second.ID)).
		AllX(context.Background())
	if len(sessions) != 1 || !sessions[0].IsSSOSession {
		t.Fatalf("expected only the SSO session to remain, got %+v", sessions)
	}
}

func TestRequiredSSOSendsNoPasswords(t *testing.T) {
	harness := newSSOTestHarness(t)
	enableMailsForTest(t, harness)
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
		organization.confirmed(url.Values{
			"Role":      {tenantrole.User.String()},
			"Email":     {"new@example.com"},
			"FirstName": {"New"},
			"LastName":  {"User"},
			"Language":  {"English"},
		}),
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
		qq.confirmed(url.Values{
			"Role":      {role.String()},
			"Email":     {email},
			"FirstName": {"Invited"},
			"LastName":  {"User"},
			"Language":  {"English"},
		}),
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
