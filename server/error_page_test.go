package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// A browser that opens a link directly has no page that could show a snackbar.
func TestFailedPageVisitShowsErrorPage(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "error-page")
	handler := func(httpx.ResponseWriter, *httpx.Request, ctxx.Context) error {
		return e.NewHTTPErrorf(http.StatusNotFound, "File not found.")
	}

	for name, wrapped := range map[string]http.HandlerFunc{
		"tx":        h.router.wrapTx(handler, true),
		"manual tx": h.router.wrapManualTx(handler),
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/error-page-test", nil)
			req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
			req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: fixture.session})
			rr := httptest.NewRecorder()
			wrapped(rr, req)

			body := rr.Body.String()
			if rr.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusNotFound)
			}
			if got := rr.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
				t.Fatalf("content type = %q", got)
			}
			for _, want := range []string{"<!DOCTYPE html>", "File not found.", `href="/dashboard/"`} {
				if !strings.Contains(strings.ToLower(body), strings.ToLower(want)) {
					t.Errorf("error page does not contain %q", want)
				}
			}
			if strings.Contains(body, "hx-swap-oob=\"beforeend:dialog") {
				t.Error("error page repeats the message in a snackbar")
			}
		})
	}
}
