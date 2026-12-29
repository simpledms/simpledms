package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/db/entmain/session"
	sessionmodel "github.com/simpledms/simpledms/model/main/session"
	"github.com/simpledms/simpledms/util/cookiex"
)

func TestChangePasswordCmdSignsOutOtherSessions(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "change-password-sessions@example.com")
	setAccountPasswordForTest(t, harness, accountx.ID, "supersecret")
	currentSession := createSessionForAccountForRulesTest(t, harness, accountx.ID)
	otherSession := createSessionForAccountForRulesTest(t, harness, accountx.ID)

	rr := changePasswordForTest(harness, currentSession, "supersecret")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
	}
	sessionExists := func(value string) bool {
		return harness.mainDB.ReadWriteConn.Session.Query().
			Where(session.Value(sessionmodel.HashValue(value))).
			ExistX(context.Background())
	}
	if !sessionExists(currentSession) {
		t.Fatal("expected current session to stay signed in")
	}
	if sessionExists(otherSession) {
		t.Fatal("expected other session to be signed out")
	}
	requireSignInMethodMail(t, harness, accountx, "The password of your account was changed.")
}

// Anybody can request a temporary password for an email address. It must not get in the way after
// it expired.
func TestChangePasswordCmdIgnoresExpiredTemporaryPassword(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "expired-temporary-password@example.com")
	setAccountPasswordForTest(t, harness, accountx.ID, "supersecret")
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID).
		SetTemporaryPasswordSalt("salt").
		SetTemporaryPasswordHash("hash").
		SetTemporaryPasswordExpiresAt(time.Now().Add(-time.Hour)).
		ExecX(context.Background())
	sessionValue := createSessionForAccountForRulesTest(t, harness, accountx.ID)

	if rr := changePasswordForTest(harness, sessionValue, "supersecret"); rr.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
	}
}

// Whoever takes over a session must not be able to try out passwords, and must not keep the owner
// from changing the password, which signs out the stolen session.
func TestChangePasswordCmdLimitsAttemptsPerSession(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "change-password-limit@example.com")
	setAccountPasswordForTest(t, harness, accountx.ID, "supersecret")
	sessionValue := createSessionForAccountForRulesTest(t, harness, accountx.ID)

	browser := newSSOTestBrowser(t, harness)
	browser.cookies[cookiex.SessionCookieName()] = sessionValue
	confirm := func(password string) *httptest.ResponseRecorder {
		return browser.post(
			harness.actions.Auth.ClearTemporaryPasswordCmd.Endpoint(), "/", confirmedFormWith(nil, password),
		)
	}

	// Commands that ask for the password share the limit, so that switching gives no more attempts.
	for attempt := range 5 {
		rr := changePasswordForTest(harness, sessionValue, "wrong-password")
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("attempt %d: status = %d, want %d", attempt+1, rr.Code, http.StatusBadRequest)
		}
		requireRefusal(t, confirm("wrong-password"), passwordWrong)
	}
	requireSSOStatus(t, confirm("supersecret"), http.StatusTooManyRequests)
	rr := changePasswordForTest(harness, sessionValue, "supersecret")
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusTooManyRequests)
	}

	ownerSessionValue := createSessionForAccountForRulesTest(t, harness, accountx.ID)
	if rr := changePasswordForTest(harness, ownerSessionValue, "supersecret"); rr.Code != http.StatusOK {
		t.Fatalf("owner: status = %d, want %d", rr.Code, http.StatusOK)
	}
}

// The limit is for guessing the current password, not for choosing the new one.
func TestChangePasswordCmdDoesNotLimitMistakesInTheNewPassword(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "change-password-mistakes@example.com")
	setAccountPasswordForTest(t, harness, accountx.ID, "supersecret")
	sessionValue := createSessionForAccountForRulesTest(t, harness, accountx.ID)

	for attempt := range 11 {
		rr := changePasswordToForTest(harness, sessionValue, "supersecret", "too short")
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("attempt %d: status = %d, want %d", attempt+1, rr.Code, http.StatusBadRequest)
		}
	}
	if rr := changePasswordForTest(harness, sessionValue, "supersecret"); rr.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
	}
}

func changePasswordForTest(
	harness *actionTestHarness,
	sessionValue string,
	currentPassword string,
) *httptest.ResponseRecorder {
	return changePasswordToForTest(harness, sessionValue, currentPassword, "new-password-123")
}

func changePasswordToForTest(
	harness *actionTestHarness,
	sessionValue string,
	currentPassword string,
	newPassword string,
) *httptest.ResponseRecorder {
	form := url.Values{}
	form.Set("CurrentOrTemporaryPassword", currentPassword)
	form.Set("NewPassword", newPassword)
	form.Set("ConfirmPassword", newPassword)
	req := httptest.NewRequest(
		http.MethodPost,
		harness.actions.Auth.ChangePasswordCmd.Endpoint(),
		strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: sessionValue})
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	return rr
}
