package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	mainprivacy "github.com/simpledms/simpledms/db/entmain/privacy"
	"github.com/simpledms/simpledms/db/entmain/session"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// The main DB has a single read-write connection and a write request's transaction holds it,
// so renewing the session must not wait for another read-write connection.
func TestWriteCommandRenewsDueSessionWithinItsTransaction(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "session-renewal-write")
	decisionCtx := mainprivacy.DecisionContext(context.Background(), mainprivacy.Allow)
	dueExpiresAt := time.Now().Add(7 * 24 * time.Hour)
	h.mainDB.ReadWriteConn.Session.Update().
		Where(session.Value(sessionmodel.HashValue(fixture.session))).
		SetExpiresAt(dueExpiresAt).
		SetDeletableAt(dueExpiresAt).
		ExecX(decisionCtx)

	requestCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request := httptest.NewRequest(
		http.MethodPost,
		h.actions.Browse.UpdateFileListPreferencesCmd.Endpoint(),
		strings.NewReader(url.Values{"ViewMode": {"table"}}.Encode()),
	).WithContext(requestCtx)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("HX-Request", "true")
	request.Header.Set("HX-Current-URL", route.Browse(
		fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID))
	request.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: fixture.session})
	response := httptest.NewRecorder()
	h.router.ServeHTTP(response, request)

	if requestCtx.Err() != nil {
		t.Fatalf("write command waited for the read-write connection: %v", requestCtx.Err())
	}
	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, response.Code, response.Body.String())
	}
	renewed := h.mainDB.ReadOnlyConn.Session.Query().
		Where(session.Value(sessionmodel.HashValue(fixture.session))).
		OnlyX(decisionCtx)
	if !renewed.ExpiresAt.After(time.Now().Add(13 * 24 * time.Hour)) {
		t.Fatalf("expected renewed session expiry, got %s", renewed.ExpiresAt)
	}
}

func TestUnusableSessionReturnsToSignInAndClearsCookie(t *testing.T) {
	h := newActionTestHarness(t)
	h.router.RegisterPage(route.DashboardRoute(), h.actions.Dashboard.DashboardPage.Handler)
	account, _ := signUpAccount(t, h, "removed@example.com")
	stale := createSessionForAccountForRulesTest(t, h, account.ID)
	h.mainDB.ReadWriteConn.Account.UpdateOneID(account.ID).SetDeletedAt(time.Now()).ExecX(t.Context())

	for name, value := range map[string]string{"empty cookie": "", "deleted account": stale} {
		t.Run(name, func(t *testing.T) {
			browser := newSSOTestBrowser(t, h)
			browser.cookies[cookiex.SessionCookieName()] = value
			response := browser.get(route.Dashboard())
			if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/" {
				t.Errorf("expected a redirect to sign-in, got status %d", response.Code)
			}
			if _, exists := browser.cookies[cookiex.SessionCookieName()]; exists {
				t.Error("the browser kept the unusable session cookie")
			}
			requireSSOStatus(t, browser.get("/"), http.StatusOK)
		})
	}
}

// A database error says nothing about the session, so it must not sign out users.
func TestDatabaseErrorKeepsSession(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "user@example.com")
	browser := newSSOTestBrowser(t, harness)
	browser.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
		t, harness, accountx.ID,
	)
	_, err := harness.mainDB.ReadWriteConn.ExecContext(
		t.Context(), "ALTER TABLE sessions RENAME TO unavailable",
	)
	if err != nil {
		t.Fatal(err)
	}

	rr := browser.post(harness.actions.Dashboard.DashboardCardsPartial.Endpoint(), "/", nil)

	requireSSOStatus(t, rr, http.StatusInternalServerError)
	if _, isSignedIn := browser.cookies[cookiex.SessionCookieName()]; !isSignedIn {
		t.Fatal("the session cookie was deleted")
	}
}
