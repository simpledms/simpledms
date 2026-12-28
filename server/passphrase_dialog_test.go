package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/cookiex"
)

// The dialog warns that the files depend on the passphrase and asks for the current one only if
// there is one.
func TestPassphraseDialogMatchesWhetherPassphraseIsSet(t *testing.T) {
	h := newActionTestHarness(t)
	const (
		email    = "passphrase-dialog@example.com"
		password = "supersecret"
	)
	createAccountWithRole(t, h.mainDB, email, password, mainrole.Admin)
	sessionCookie := signInAndGetSessionCookie(t, h, email, password)
	post := func(endpoint string, form url.Values) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.AddCookie(sessionCookie)
		rr := httptest.NewRecorder()
		h.router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("POST %s: status %d: %s", endpoint, rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	cmd := h.actions.Admin.ChangePassphraseCmd
	dialogEndpoint := cmd.FormEndpointWithParams(actionx.ResponseWrapperDialog, "")

	dialog := post(dialogEndpoint, nil)
	if !strings.Contains(dialog, "Set passphrase") ||
		!strings.Contains(dialog, "Without the passphrase, all files are lost.") ||
		strings.Contains(dialog, "CurrentPassphrase") {
		t.Fatalf("unexpected dialog without a passphrase: %s", dialog)
	}

	snackbar := post(cmd.Endpoint(), url.Values{
		"NewPassphrase":        {"application-passphrase"},
		"ConfirmNewPassphrase": {"application-passphrase"},
	})
	if !strings.Contains(snackbar, "Passphrase set.") {
		t.Fatalf("unexpected confirmation: %s", snackbar)
	}

	dialog = post(dialogEndpoint, nil)
	if !strings.Contains(dialog, "Change passphrase") || !strings.Contains(dialog, "CurrentPassphrase") {
		t.Fatalf("unexpected dialog with a passphrase: %s", dialog)
	}
}

// Somebody with the stolen session of an admin could make all files unreadable after a restart.
func TestSettingTheFirstPassphraseNeedsARecentSignIn(t *testing.T) {
	h := newActionTestHarness(t)
	admin, _ := signUpAccount(t, h, "admin@example.com")
	h.mainDB.ReadWriteConn.Account.UpdateOneID(admin.ID).SetRole(mainrole.Admin).ExecX(t.Context())
	cmd := h.actions.Admin.ChangePassphraseCmd
	browser := newSSOTestBrowser(t, h)
	form := url.Values{
		"NewPassphrase":        {"application-passphrase"},
		"ConfirmNewPassphrase": {"application-passphrase"},
	}

	oldSession := createSessionSignedInAt(t, h, admin.ID, time.Now().Add(-time.Hour))
	browser.cookies[cookiex.SessionCookieName()] = oldSession
	requireSSOStatus(t, browser.post(cmd.FormEndpoint(), "/", nil), http.StatusForbidden)
	requireSSOStatus(t, browser.post(cmd.Endpoint(), "/", form), http.StatusForbidden)

	browser.cookies[cookiex.SessionCookieName()] = createSessionSignedInAt(t, h, admin.ID, time.Now())
	requireSSOStatus(t, browser.post(cmd.FormEndpoint(), "/", nil), http.StatusOK)
	requireSSOStatus(t, browser.post(cmd.Endpoint(), "/", form), http.StatusOK)

	// From now on, the current passphrase protects it.
	browser.cookies[cookiex.SessionCookieName()] = oldSession
	requireSSOStatus(t, browser.post(cmd.FormEndpoint(), "/", nil), http.StatusOK)
}
