package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/util/httpx"

	"github.com/simpledms/simpledms/ctxx"
)

// HTMX follows a redirect silently, so a dialog would close as if its content had been saved.
func TestSignedOutCommandReportsExpiredSessionInsteadOfRedirecting(t *testing.T) {
	h := newActionTestHarness(t)
	form := url.Values{"Name": {"Draft"}, "Type": {"Simple"}}
	req := httptest.NewRequest(
		http.MethodPost, h.actions.Tagging.CreateTagCmd.Endpoint(), strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	h.router.ServeHTTP(rr, req)

	assertErrorSnackbar(
		t,
		rr,
		http.StatusUnauthorized,
		"Your session has expired. Please reload the page and sign in again.",
	)
}

// Without HX-Redirect, HTMX would show the sign-in page inside the element that was clicked.
func TestSignedOutHTMXNavigationOpensSignInPage(t *testing.T) {
	h := newActionTestHarness(t)
	h.router.RegisterPage("GET /test-private/", func(
		rw httpx.ResponseWriter, _ *httpx.Request, _ ctxx.Context,
	) error {
		rw.WriteHeader(http.StatusNoContent)
		return nil
	})
	req := httptest.NewRequest(http.MethodGet, "/test-private/", nil)
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	h.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK || rr.Header().Get("HX-Redirect") != "/" {
		t.Fatalf("status = %d, HX-Redirect = %q, want 200 and /",
			rr.Code, rr.Header().Get("HX-Redirect"))
	}
}
