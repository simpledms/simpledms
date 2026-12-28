package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entmain/ssoidentity"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/spacerole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/mcpcredential"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/model/main/webdavcredential"
	"github.com/simpledms/simpledms/ui/uix/route"
)

// ssoTestDevice uses one MCP and one WebDAV credential of an account.
type ssoTestDevice struct {
	organization *ssoTestOrganization
	accountID    int64
	space        *enttenant.Space
	webDAV       *webdavcredential.CreateResult
	mcpToken     string
}

// newDevice creates credentials for a user of the organization, who gets access to a new Space.
func (qq *ssoTestOrganization) newDevice(email string) *ssoTestDevice {
	t := qq.browser.t
	t.Helper()
	tenantDB, _ := qq.harness.tenantDBs.Load(qq.tenant.ID)
	tenantx := qq.harness.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), qq.tenant.ID)
	accountx := qq.accountByEmail(email)
	spaceName := "Space of " + email

	mainTx, tenantTx, ownerCtx := newTenantContext(t, qq.harness, qq.owner, tenantx, tenantDB)
	createSpaceViaCmd(t, qq.harness.actions, ownerCtx, spaceName)
	spacex := tenantTx.Space.Query().Where(space.Name(spaceName)).OnlyX(ownerCtx)
	if accountx.ID != qq.owner.ID {
		tenantTx.SpaceUserAssignment.Create().
			SetSpaceID(spacex.ID).
			SetUserID(tenantTx.User.Query().Where(user.AccountID(accountx.ID)).OnlyX(ownerCtx).ID).
			SetRole(spacerole.User).
			SaveX(ctxx.NewSpaceContext(ownerCtx, spacex))
	}
	commitTestTxs(t, mainTx, tenantTx)

	device := &ssoTestDevice{organization: qq, accountID: accountx.ID, space: spacex}
	mainTx, tenantTx, ctx := newTenantContext(t, qq.harness, accountx, tenantx, tenantDB)
	result, err := webdavcredential.NewCredentialService().CreateOwnerCredential(
		ctxx.NewSpaceContext(ctx, tenantTx.Space.Query().Where(space.ID(spacex.ID)).OnlyX(ctx)),
		"Scanner "+email,
		webDAVTestURL(tenantx, spacex, "/"),
		0,
		false,
		webdavcredential.Permissions{CanUploadToInbox: true},
	)
	if err != nil {
		t.Fatal(err)
	}
	device.webDAV = result
	commitTestTxs(t, mainTx, tenantTx)

	err = withMainContext(t, qq.harness, accountx, func(_ *entmain.Tx, ctx *ctxx.MainContext) error {
		ctx.IsTemporarySession = false
		device.mcpToken, err = mcpcredential.NewCredentialService().Create(
			ctx,
			qq.id,
			spacex.PublicID.String(),
			"Agent "+email,
			true,
		)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return device
}

func (qq *ssoTestOrganization) accountByEmail(email string) *entmain.Account {
	return qq.harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())
}

func (qq *ssoTestDevice) requestWebDAV() *httptest.ResponseRecorder {
	return webDAVRequest(
		qq.organization.browser.t,
		qq.organization.harness,
		qq.webDAV.Username,
		qq.webDAV.Secret,
		"PROPFIND",
		webDAVTestURL(qq.organization.tenant, qq.space, "/"),
		strings.NewReader(webDAVPropfindBody),
		func(req *http.Request) { req.Header.Set("Depth", "0") },
	)
}

func (qq *ssoTestDevice) requestMCP() *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_space","arguments":{}}}`,
	))
	req.Header.Set("Authorization", "Bearer "+qq.mcpToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rr := httptest.NewRecorder()
	qq.organization.harness.router.ServeHTTP(rr, req)
	return rr
}

func (qq *ssoTestDevice) requireAccess(want bool) {
	t := qq.organization.browser.t
	t.Helper()
	webDAV, mcp := qq.requestWebDAV(), qq.requestMCP()
	if want {
		requireSSOStatus(t, webDAV, http.StatusMultiStatus)
		requireSSOStatus(t, mcp, http.StatusOK)
		if !strings.Contains(mcp.Body.String(), qq.space.PublicID.String()) {
			t.Fatalf("expected MCP to read the Space, got %s", mcp.Body.String())
		}
		return
	}
	for _, response := range []*httptest.ResponseRecorder{webDAV, mcp} {
		// A 401 would make clients ask for new credentials.
		requireSSOStatus(t, response, http.StatusForbidden)
		if !strings.Contains(response.Body.String(), "Please sign in to SimpleDMS with SSO.") {
			t.Fatalf("expected the reason, got %q", response.Body.String())
		}
	}
}

// setConfirmedSince moves the time of the last confirmation by the provider.
func (qq *ssoTestDevice) setConfirmedSince(since time.Duration) {
	qq.organization.browser.t.Helper()
	count := qq.organization.harness.mainDB.ReadWriteConn.SSOIdentity.Update().
		Where(ssoidentity.AccountID(qq.accountID)).
		SetLastUsedAt(time.Now().Add(-since)).
		SaveX(context.Background())
	if count != 1 {
		qq.organization.browser.t.Fatalf("expected one link, got %d", count)
	}
}

const ssoTestConfirmationWindow = sso.CredentialConfirmationDays * 24 * time.Hour

func newSSODeviceTest(t *testing.T) *ssoTestOrganization {
	t.Helper()
	organization := newSSOTestOrganization(t, newSSOTestHarness(t), "owner@example.com")
	organization.connect()
	organization.test()
	return organization
}

func TestCredentialsNeedRecentConfirmationByProvider(t *testing.T) {
	organization := newSSODeviceTest(t)
	browser := organization.invite("user@example.com", tenantrole.User)
	device := organization.newDevice("user@example.com")

	device.requireAccess(true)
	device.setConfirmedSince(ssoTestConfirmationWindow - 2*time.Hour)
	device.requireAccess(true)
	device.setConfirmedSince(ssoTestConfirmationWindow + 2*time.Hour)
	device.requireAccess(false)

	// A new sign-in and the regular check of a session both confirm the user.
	requireSSODashboard(t, newSSOTestBrowser(t, organization.harness).signIn(
		organization,
		ssoClaims("user@example.com", "user@example.com"),
	))
	device.requireAccess(true)
	device.setConfirmedSince(ssoTestConfirmationWindow + 2*time.Hour)
	browser.setCheckDueSince(time.Minute)
	browser.get(organization.provider.authorize(
		browser.startCheck(organization, route.Dashboard()),
		ssoClaims("user@example.com", "user@example.com"),
	))
	device.requireAccess(true)
}

func TestPostponedSessionCheckDoesNotConfirmCredentials(t *testing.T) {
	organization := newSSODeviceTest(t)
	browser := organization.invite("user@example.com", tenantrole.User)
	device := organization.newDevice("user@example.com")
	device.setConfirmedSince(ssoTestConfirmationWindow + 2*time.Hour)
	browser.setCheckDueSince(time.Minute)
	authCodeURL := browser.startCheck(organization, route.Dashboard())
	callback := organization.provider.authorize(
		authCodeURL,
		ssoClaims("user@example.com", "user@example.com"),
	)
	organization.provider.server.Close()

	if location := browser.get(callback).Header().Get("Location"); location != route.Dashboard() {
		t.Fatalf("expected the check to be postponed, got %q", location)
	}
	device.requireAccess(false)
}

// Nobody would notice in time that integrations stop, so requiring SSO says it beforehand.
func TestRequiringSSOPausesCredentialsOfUsersWhoNeverUsedIt(t *testing.T) {
	organization := newSSODeviceTest(t)
	organization.enableOwnerPasskey()
	organization.createUser("user@example.com", tenantrole.User)
	device := organization.newDevice("user@example.com")
	ownerDevice := organization.newDevice("owner@example.com")

	device.requireAccess(true)
	settings := organization.browser.get(route.OrganizationSettings(organization.id)).Body.String()
	if !strings.Contains(settings, "MCP and WebDAV credentials stop working") {
		t.Fatal("expected the confirmation to announce the pause")
	}
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	device.requireAccess(false)
	requireSSODashboard(t, newSSOTestBrowser(t, organization.harness).signIn(
		organization,
		ssoClaims("user-subject", "user@example.com"),
	))
	device.requireAccess(true)

	// Owners sign in without the provider when it fails. Their integrations go on too.
	ownerDevice.setConfirmedSince(ssoTestConfirmationWindow + 2*time.Hour)
	ownerDevice.requireAccess(true)
}

func TestCredentialsFollowTheOrganizationThatOwnsTheAccount(t *testing.T) {
	organization := newSSODeviceTest(t)
	organization.enableOwnerPasskey()
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	organization.createUser("guest@example.com", tenantrole.User)
	guest := organization.accountByEmail("guest@example.com")
	organization.harness.mainDB.ReadWriteConn.TenantAccountAssignment.Update().
		Where(tenantaccountassignment.AccountID(guest.ID)).
		SetIsOwningTenant(false).
		ExecX(context.Background())

	organization.newDevice("guest@example.com").requireAccess(true)
}

// A disabled user never signs in again, so nothing else would end their access.
func TestChangedProviderDoesNotGiveAccessBack(t *testing.T) {
	organization := newSSODeviceTest(t)
	organization.invite("user@example.com", tenantrole.User)
	device := organization.newDevice("user@example.com")
	setAccountPasswordForTest(t, organization.harness, device.accountID, "supersecret")
	device.setConfirmedSince(ssoTestConfirmationWindow + 2*time.Hour)

	requireSSOStatus(
		t,
		organization.save(organization.provider.issuer(), "other-client", ssoTestClientSecret),
		http.StatusOK,
	)
	device.requireAccess(false)
	visitor := newSSOTestBrowser(t, organization.harness)
	requireSSOStatus(t, visitor.post("/-/auth/sign-in-cmd", "/", url.Values{
		"Email":    {"user@example.com"},
		"Password": {"supersecret"},
	}), http.StatusForbidden)

	// After the new test, the user is linked by email again, although the provider's user changed.
	requireSSOStatus(
		t,
		organization.save(organization.provider.issuer(), ssoTestClientID, ssoTestClientSecret),
		http.StatusOK,
	)
	organization.test()
	requireSSODashboard(t, visitor.signIn(organization, ssoClaims("new-subject", "user@example.com")))
	device.requireAccess(true)
}

// The confirmations of the replaced provider say nothing about the users of the new one.
func TestChangedProviderPausesCredentials(t *testing.T) {
	organization := newSSODeviceTest(t)
	organization.invite("user@example.com", tenantrole.User)
	device := organization.newDevice("user@example.com")
	device.requireAccess(true)

	requireSSOStatus(
		t,
		organization.save(organization.provider.issuer(), "other-client", ssoTestClientSecret),
		http.StatusOK,
	)
	device.requireAccess(false)
}

func TestCredentialPagesExplainSSOConfirmationToUsers(t *testing.T) {
	organization := newSSODeviceTest(t)
	user := organization.invite("user@example.com", tenantrole.User)
	organization.newDevice("user@example.com")
	organization.newDevice("owner@example.com")

	dashboard := organization.harness.actions.Dashboard
	for currentPath, endpoint := range map[string]string{
		route.MCPCredentials():    dashboard.MCPCredentialListPartial.Endpoint(),
		route.WebDAVCredentials(): dashboard.WebDAVCredentialListPartial.Endpoint(),
	} {
		for browser, want := range map[*ssoTestBrowser]bool{user: true, organization.browser: false} {
			list := browser.post(endpoint, currentPath, nil)
			requireSSOStatus(t, list, http.StatusOK)
			if got := strings.Contains(list.Body.String(), "if you do not sign in with SSO for 7 days"); got != want {
				t.Errorf("%s explains the confirmation = %t, want %t", currentPath, got, want)
			}
		}
	}
}

// While SSO is optional, a user who was disabled at the provider must not get in with a password.
func TestUsersOfOptionalSSOCannotGoBackToPasswords(t *testing.T) {
	organization := newSSODeviceTest(t)
	harness := organization.harness
	enableMailsForTest(t, harness)
	organization.createUser("user@example.com", tenantrole.User)
	userAccount := organization.accountByEmail("user@example.com")
	for _, accountID := range []int64{organization.owner.ID, userAccount.ID} {
		setAccountPasswordForTest(t, harness, accountID, "supersecret")
	}
	requirePassword := func(email string, want int) {
		t.Helper()
		// Attempts have to be some seconds apart.
		harness.mainDB.ReadWriteConn.Account.Update().ClearLastLoginAttemptAt().ExecX(context.Background())
		browser := newSSOTestBrowser(t, harness)
		requireSSOStatus(t, browser.post("/-/auth/sign-in-cmd", "/", url.Values{
			"Email":    {email},
			"Password": {"supersecret"},
		}), want)
		if want != http.StatusOK {
			browser.requireSignedOut()
		}
	}
	sessions := func(accountID int64, isSSO bool) int {
		return harness.mainDB.ReadWriteConn.Session.Query().
			Where(session.AccountID(accountID), session.IsSSOSession(isSSO)).
			CountX(context.Background())
	}

	requirePassword("user@example.com", http.StatusOK)
	requireSSODashboard(t, newSSOTestBrowser(t, harness).signIn(
		organization,
		ssoClaims("user-subject", "user@example.com"),
	))
	if sessions(userAccount.ID, false) != 0 || sessions(userAccount.ID, true) != 1 {
		t.Fatal("expected the first SSO sign-in to end the sessions without SSO")
	}
	requirePassword("user@example.com", http.StatusForbidden)
	mailCount := harness.mainDB.ReadWriteConn.Mail.Query().CountX(context.Background())
	requireSSOStatus(t, newSSOTestBrowser(t, harness).post("/-/auth/reset-password-cmd", "/", url.Values{
		"Email": {"user@example.com"},
	}), http.StatusOK)
	if harness.mainDB.ReadWriteConn.Mail.Query().CountX(context.Background()) != mailCount {
		t.Fatal("expected no mail with a password that does not work")
	}

	// Owners have to be able to repair the connection, although they tested it.
	requirePassword("owner@example.com", http.StatusOK)

	// If the provider fails, an owner can give the user the password back.
	requireSSOStatus(t, organization.browser.post(
		harness.actions.ManageTenantUsers.ResetSSOLinkCmd.Endpoint(),
		route.ManageUsersOfTenant(organization.id),
		url.Values{"UserID": {organization.userID("user@example.com")}},
	), http.StatusOK)
	requirePassword("user@example.com", http.StatusOK)
}

// The password works again after a link reset, so the form must not tell whether it is correct.
func TestSignInDoesNotConfirmPasswordsOfSSOUsers(t *testing.T) {
	organization := newSSODeviceTest(t)
	harness := organization.harness
	organization.invite("user@example.com", tenantrole.User)
	userAccount := organization.accountByEmail("user@example.com")
	setAccountPasswordForTest(t, harness, userAccount.ID, "supersecret")

	for _, password := range []string{"supersecret", "wrong-password"} {
		// Attempts have to be some seconds apart.
		harness.mainDB.ReadWriteConn.Account.Update().ClearLastLoginAttemptAt().ExecX(t.Context())
		response := newSSOTestBrowser(t, harness).post("/-/auth/sign-in-cmd", "/", url.Values{
			"Email":    {"user@example.com"},
			"Password": {password},
		})
		requireSSOStatus(t, response, http.StatusForbidden)
		if !strings.Contains(response.Body.String(), "Please sign in with SSO.") {
			t.Fatalf("expected the SSO hint for %q, got %q", password, response.Body.String())
		}
	}
}
