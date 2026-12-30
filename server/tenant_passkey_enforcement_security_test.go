package server

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/httpx"
)

func TestToggleTenantPasskeyEnforcementRequiresUnexpiredTargetOwnership(t *testing.T) {
	for _, tc := range []struct {
		name       string
		expiresIn  time.Duration
		wantStatus int
	}{
		{
			name:       "expired owner with active membership elsewhere",
			expiresIn:  -time.Hour,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "owner whose assignment expires in the future",
			expiresIn:  time.Hour,
			wantStatus: http.StatusOK,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness := newPasskeyTestHarness(t)
			const email = "passkey-policy-owner@example.com"
			const password = "supersecret"
			createAccount(t, harness.mainDB, email, password)
			cookie := signInAndGetSessionCookie(t, harness, email, password)
			ctx := context.Background()
			actor := harness.mainDB.ReadWriteConn.Account.Query().
				Where(account.Email(entx.NewCIText(email))).OnlyX(ctx)
			// Without a passkey the session could only set one up.
			device := storedPasskeyTestDevice(t, harness, actor.ID)
			target := createTenantWithPasskeyPolicy(t, harness.mainDB, "Target organization", true, true)
			harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
				SetTenantID(target.ID).
				SetAccountID(actor.ID).
				SetRole(tenantrole.Owner).
				SetExpiresAt(time.Now().Add(tc.expiresIn)).
				SaveX(ctx)

			form := confirmedFormWith(url.Values{
				"TenantID":        {target.PublicID.String()},
				"EnforcePasskeys": {"false"},
			}, device.identityConfirmation())
			req := httptest.NewRequest(
				http.MethodPost,
				harness.actions.Dashboard.ToggleTenantPasskeyEnforcementCmd.Endpoint(),
				strings.NewReader(form.Encode()),
			)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			req.Header.Set("HX-Current-URL", "https://example.com/dashboard/")
			req.AddCookie(cookie)
			rr := httptest.NewRecorder()
			harness.router.ServeHTTP(rr, req)
			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rr.Code, tc.wantStatus, rr.Body.String())
			}

			updated := harness.mainDB.ReadWriteConn.Tenant.GetX(ctx, target.ID)
			wantEnforced := tc.wantStatus == http.StatusForbidden
			if updated.PasskeyAuthEnforced != wantEnforced {
				t.Fatalf("passkey enforcement = %t, want %t", updated.PasskeyAuthEnforced, wantEnforced)
			}
			if wantEnforced && rr.Header().Get("HX-Trigger") != "" {
				t.Fatal("rejected policy change emitted a success event")
			}
		})
	}
}

// A session that started with a password must not outlive the switch to passkeys. Sessions do not
// tell how somebody signed in, so all without SSO end, also of members from other organizations.
func TestEnforcingPasskeysSignsOutMembers(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	db := harness.mainDB.ReadWriteConn
	owner, tenantx := signUpAccount(t, harness, "owner@example.com")
	guest, _ := signUpAccount(t, harness, "guest@example.com")
	former, _ := signUpAccount(t, harness, "former@example.com")
	outsider, _ := signUpAccount(t, harness, "outsider@example.com")
	assignAccountToTenant(t, harness.mainDB, tenantx.ID, guest.ID, tenantrole.User, false)
	db.TenantAccountAssignment.Create().
		SetTenantID(tenantx.ID).
		SetAccountID(former.ID).
		SetRole(tenantrole.User).
		SetExpiresAt(time.Now().Add(-time.Hour)).
		ExecX(t.Context())

	device := storedPasskeyTestDevice(t, harness, owner.ID)

	browser := newSSOTestBrowser(t, harness)
	ownerSession := createSessionForAccountForRulesTest(t, harness, owner.ID)
	browser.cookies[cookiex.SessionCookieName()] = ownerSession
	guestSSOSession := createSSOSessionForEnforcementTest(t, harness, guest.ID)
	sessions := []struct {
		name         string
		value        string
		wantSignedIn bool
	}{
		{"acting owner", ownerSession, true},
		{"owner on another device", createSessionForAccountForRulesTest(t, harness, owner.ID), false},
		{"member from another organization", createSessionForAccountForRulesTest(t, harness, guest.ID), false},
		{"member with SSO", guestSSOSession, true},
		{"former member", createSessionForAccountForRulesTest(t, harness, former.ID), true},
		{"outsider", createSessionForAccountForRulesTest(t, harness, outsider.ID), true},
	}

	enforcePasskeys := func() {
		t.Helper()
		requireSSOStatus(t, browser.post(
			harness.actions.Dashboard.ToggleTenantPasskeyEnforcementCmd.Endpoint(),
			route.Dashboard(),
			confirmedFormWith(
				url.Values{"TenantID": {tenantx.PublicID.String()}, "EnforcePasskeys": {"true"}},
				device.identityConfirmation(),
			),
		), http.StatusOK)
	}
	enforcePasskeys()

	for _, sessionx := range sessions {
		if got := initialPasswordSessionExists(harness, sessionx.value); got != sessionx.wantSignedIn {
			t.Errorf("%s is signed in = %v, want %v", sessionx.name, got, sessionx.wantSignedIn)
		}
	}

	// For example with a click in a tab that still shows the old state.
	newSession := createSessionForAccountForRulesTest(t, harness, guest.ID)
	enforcePasskeys()
	if !initialPasswordSessionExists(harness, newSession) {
		t.Error("enforcing passkeys again signed out a member who signed in under the policy")
	}
}

// Without a passkey, the owner could not turn enforcement off again, and there might be nobody
// else who can.
func TestOwnersNeedAPasskeyToEnforcePasskeys(t *testing.T) {
	harness := newActionTestHarness(t)
	owner, tenantx := signUpAccount(t, harness, "owner@example.com")
	tenantx.Update().SetPlan(plan.Pro).ExecX(t.Context())
	setAccountPasswordForTest(t, harness, owner.ID, identityTestPassword)

	for _, tc := range []struct {
		name         string
		session      string
		wantStatus   int
		wantEnforced bool
	}{
		{
			name:       "without a passkey",
			session:    createSessionForAccountForRulesTest(t, harness, owner.ID),
			wantStatus: http.StatusBadRequest,
		},
		{
			name:         "with SSO",
			session:      createSSOSessionForEnforcementTest(t, harness, owner.ID),
			wantStatus:   http.StatusOK,
			wantEnforced: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			browser := newSSOTestBrowser(t, harness)
			browser.cookies[cookiex.SessionCookieName()] = tc.session
			rr := browser.post(
				harness.actions.Dashboard.ToggleTenantPasskeyEnforcementCmd.Endpoint(),
				route.Dashboard(),
				confirmedForm(url.Values{
					"TenantID": {tenantx.PublicID.String()}, "EnforcePasskeys": {"true"},
				}),
			)
			requireSSOStatus(t, rr, tc.wantStatus)
			tenantx := harness.mainDB.ReadWriteConn.Tenant.GetX(t.Context(), tenantx.ID)
			if tenantx.PasskeyAuthEnforced != tc.wantEnforced {
				t.Errorf("enforced = %v, want %v", tenantx.PasskeyAuthEnforced, tc.wantEnforced)
			}
		})
	}
}

func createSSOSessionForEnforcementTest(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
) string {
	t.Helper()
	value := rand.Text()
	harness.mainDB.ReadWriteConn.Session.Create().
		SetValue(sessionmodel.HashValue(value)).
		SetAccountID(accountID).
		SetIsTemporarySession(false).
		SetIsSSOSession(true).
		SetExpiresAt(time.Now().Add(time.Hour)).
		SetDeletableAt(time.Now().Add(time.Hour)).
		ExecX(t.Context())
	return value
}

// Members who are added later keep their sessions. Without a passkey they can only set one up and
// open the pages that everybody can open, such as the legal pages.
func TestPasskeyEnforcementRestrictsSessionsWithoutPasskey(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	noContent := func(rw httpx.ResponseWriter, _ *httpx.Request, _ ctxx.Context) error {
		rw.WriteHeader(http.StatusNoContent)
		return nil
	}
	harness.router.RegisterPublicPage("GET /test-public/", noContent)
	harness.router.RegisterPage("GET /test-private/", noContent)
	owner, tenantx := signUpAccount(t, harness, "owner@example.com")
	harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(tenantx.ID).
		SetPasskeyAuthEnforced(true).
		ExecX(t.Context())
	browser := newSSOTestBrowser(t, harness)
	browser.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(t, harness, owner.ID)
	setAccountPasswordForTest(t, harness, owner.ID, identityTestPassword)
	stopEnforcing := func(proof string) bool {
		rr := browser.post(
			harness.actions.Dashboard.ToggleTenantPasskeyEnforcementCmd.Endpoint(),
			route.Dashboard(),
			confirmedFormWith(url.Values{
				"TenantID": {tenantx.PublicID.String()}, "EnforcePasskeys": {"false"},
			}, proof),
		)
		requireSSOStatus(t, rr, http.StatusOK)
		return !harness.mainDB.ReadWriteConn.Tenant.GetX(t.Context(), tenantx.ID).PasskeyAuthEnforced
	}

	if stopEnforcing(identityTestPassword) {
		t.Fatal("a session without a passkey can do more than set one up")
	}
	newDevice := newPasskeyTestDevice(t, harness)
	newDevice.ssoTestBrowser = browser
	requireSSOStatus(t, newDevice.requestRegistration(identityTestPassword), http.StatusOK)
	requireSSOStatus(t, browser.get("/test-public/"), http.StatusNoContent)
	requireSSOStatus(t, browser.get("/test-private/"), http.StatusSeeOther)
	// Commands for visitors can do more for signed-in accounts, such as sign-ups by admins.
	command := browser.post(
		harness.actions.Auth.ResetPasswordCmd.Endpoint(),
		route.Dashboard(),
		url.Values{"Email": {"owner@example.com"}},
	)
	if got := command.Header().Get("HX-Redirect"); got != route.Dashboard() {
		t.Errorf("a command for visitors redirects to %q, want %q", got, route.Dashboard())
	}

	device := storedPasskeyTestDevice(t, harness, owner.ID)
	if !stopEnforcing(device.identityConfirmation()) {
		t.Fatal("an account with a passkey is still restricted")
	}
}
