package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// The router turns every e.HTTPError into one error snackbar that auto-dismisses after 10
// seconds, translated into the visitor's language, and into a JSON message for
// clients that accept JSON.

var errorSnackbarTimeout = regexp.MustCompile(`simpledmsMountSnackbar\(\s*document\.getElementById\('[^']*'\),\s*10000\s*,\s*\)`)

func TestHTTPErrorSnackbarIsTranslatedForTxAndManualTxHandlers(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "http-error-snackbar")
	setAccountLanguage(t, h, fixture, language.German)
	handler := func(httpx.ResponseWriter, *httpx.Request, ctxx.Context) error {
		return e.NewHTTPErrorf(
			http.StatusForbidden,
			"You are not allowed to access this organization.",
		)
	}

	for name, wrapped := range map[string]http.HandlerFunc{
		"tx":        h.router.wrapTx(handler, true),
		"manual tx": h.router.wrapManualTx(handler),
	} {
		t.Run(name, func(t *testing.T) {
			response := serveHTTPErrorRequest(wrapped, fixture.session, "")
			assertErrorSnackbar(
				t,
				response,
				http.StatusForbidden,
				"Du hast keine Berechtigung, auf diese Organisation zuzugreifen.",
			)
		})
	}

	response := serveHTTPErrorRequest(
		h.router.wrapTx(handler, true), fixture.session, "application/json",
	)
	assertJSONErrorMessage(
		t, response, http.StatusForbidden, "You are not allowed to access this organization.",
	)
}

// Formatted messages are translated from their template, with the arguments applied after the
// lookup; JSON clients receive the formatted English text.
func TestFormattedHTTPErrorSnackbarIsTranslatedFromTemplate(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "formatted-http-error-snackbar")
	setAccountLanguage(t, h, fixture, language.German)
	handler := func(httpx.ResponseWriter, *httpx.Request, ctxx.Context) error {
		return e.NewHTTPErrorf(
			http.StatusRequestEntityTooLarge,
			"Upload is too large. Maximum allowed size is %s.",
			"10 MB",
		)
	}

	for name, wrapped := range map[string]http.HandlerFunc{
		"tx":        h.router.wrapTx(handler, true),
		"manual tx": h.router.wrapManualTx(handler),
	} {
		t.Run(name, func(t *testing.T) {
			response := serveHTTPErrorRequest(wrapped, fixture.session, "")
			assertErrorSnackbar(
				t,
				response,
				http.StatusRequestEntityTooLarge,
				"Upload ist zu gross. Die maximal erlaubte Grösse ist 10 MB.",
			)
		})
	}

	response := serveHTTPErrorRequest(
		h.router.wrapTx(handler, true), fixture.session, "application/json",
	)
	assertJSONErrorMessage(
		t,
		response,
		http.StatusRequestEntityTooLarge,
		"Upload is too large. Maximum allowed size is 10 MB.",
	)
}

// Arguments such as user-provided names are inserted as they are; a '%' in them is not a
// format verb.
func TestFormattedHTTPErrorSnackbarRendersPercentInArgumentLiterally(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "percent-http-error-snackbar")
	setAccountLanguage(t, h, fixture, language.German)
	handler := func(httpx.ResponseWriter, *httpx.Request, ctxx.Context) error {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Field «%s» is already added to this document type.",
			"100% done",
		)
	}

	response := serveHTTPErrorRequest(h.router.wrapTx(handler, true), fixture.session, "")
	assertErrorSnackbar(
		t,
		response,
		http.StatusBadRequest,
		"Feld «100% done» ist diesem Dokumenttyp bereits hinzugefügt.",
	)
}

// The inactive-organization sign-in error shows the same text in the snackbar of the password
// form and in the JSON message read by the passkey sign-in script.
func TestInactiveOrganizationSignInErrorSnackbarAndJSONMessage(t *testing.T) {
	h := newActionTestHarness(t)
	attempts := 0
	signIn := func(acceptLanguage string, accept string) *httptest.ResponseRecorder {
		// Attempts for the same account have to be some seconds apart.
		attempts++
		email := fmt.Sprintf("inactive-organization-snackbar-%d@example.com", attempts)
		createAccount(t, h.mainDB, email, "supersecret")
		form := url.Values{"Email": {email}, "Password": {"supersecret"}}
		req := httptest.NewRequest(
			http.MethodPost, "/-/auth/sign-in-cmd", strings.NewReader(form.Encode()),
		)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.Header.Set("Accept-Language", acceptLanguage)
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		rr := httptest.NewRecorder()
		h.router.ServeHTTP(rr, req)
		return rr
	}

	assertErrorSnackbar(
		t,
		signIn("de", ""),
		http.StatusForbidden,
		"Deine Organisation ist nicht mehr aktiv. Bitte kontaktiere den Support.",
	)
	assertErrorSnackbar(
		t,
		signIn("en", ""),
		http.StatusForbidden,
		"Your organization is no longer active. Please contact support.",
	)
	assertJSONErrorMessage(
		t,
		signIn("de", "application/json"),
		http.StatusForbidden,
		"Your organization is no longer active. Please contact support.",
	)
}

// Signed-in visitors see texts in their account language, not in the Accept-Language one.
func setAccountLanguage(
	t *testing.T,
	h *actionTestHarness,
	fixture *mcpFixture,
	lang language.Language,
) {
	t.Helper()
	h.mainDB.ReadWriteConn.Account.UpdateOneID(fixture.account.ID).
		SetLanguage(lang).
		ExecX(context.Background())
}

func serveHTTPErrorRequest(
	handler http.HandlerFunc,
	session string,
	accept string,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/-/http-error-snackbar-test", nil)
	req.Header.Set("HX-Request", "true")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
	rr := httptest.NewRecorder()
	handler(rr, req)
	return rr
}

func assertErrorSnackbar(
	t *testing.T,
	response *httptest.ResponseRecorder,
	wantStatus int,
	wantText string,
) {
	t.Helper()
	body := response.Body.String()
	if response.Code != wantStatus {
		t.Fatalf("expected status %d, got %d: %s", wantStatus, response.Code, body)
	}
	if count := strings.Count(body, "js-snackbar"); count != 1 {
		t.Fatalf("expected exactly one snackbar, got %d: %s", count, body)
	}
	if !strings.Contains(body, wantText) {
		t.Fatalf("expected snackbar text %q, got: %s", wantText, body)
	}
	if !errorSnackbarTimeout.MatchString(body) {
		t.Fatalf("expected auto-dismiss timeout of 10000 ms, got: %s", body)
	}
}

func assertJSONErrorMessage(
	t *testing.T,
	response *httptest.ResponseRecorder,
	wantStatus int,
	wantMessage string,
) {
	t.Helper()
	if response.Code != wantStatus {
		t.Fatalf("expected status %d, got %d: %s", wantStatus, response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("expected JSON content type, got %q", got)
	}
	var body struct{ Message string }
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %s: %v", response.Body.String(), err)
	}
	if body.Message != wantMessage {
		t.Fatalf("expected message %q, got %q", wantMessage, body.Message)
	}
}
