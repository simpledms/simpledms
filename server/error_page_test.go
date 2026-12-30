package server

import (
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

func TestLinkOfDeletedFolderIsNotFoundWithoutPanic(t *testing.T) {
	h := newActionTestHarness(t)
	h.router.RegisterPage(route.BrowseRoute(true), h.actions.Browse.BrowsePage.Handler)
	fixture := newMCPFixtureWithWrites(t, h, "deleted-folder")
	var output strings.Builder
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)

	req := httptest.NewRequest(
		http.MethodGet,
		route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, util.NewPublicID()),
		nil,
	)
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: fixture.session})
	rr := httptest.NewRecorder()
	h.router.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rr.Code)
	}
	if strings.Contains(output.String(), "recovered panic") {
		t.Error("the request panicked")
	}
}

// A browser that opens a link directly has no page that could show a snackbar. The same applies
// if another app shares files, which the browser sends as a form.
func TestFailedPageVisitShowsErrorPage(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "error-page")
	handler := func(httpx.ResponseWriter, *httpx.Request, ctxx.Context) error {
		return e.NewHTTPErrorf(http.StatusNotFound, "File not found.")
	}

	for name, tc := range map[string]struct {
		wrapped http.HandlerFunc
		method  string
	}{
		"tx":        {h.router.wrapTx(handler, true), http.MethodGet},
		"manual tx": {h.router.wrapManualTx(handler), http.MethodGet},
		"share":     {h.router.wrapManualTx(handler), http.MethodPost},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/error-page-test", nil)
			req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
			req.Header.Set("Sec-Fetch-Dest", "document")
			req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: fixture.session})
			rr := httptest.NewRecorder()
			tc.wrapped(rr, req)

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
			if strings.Contains(body, "hx-swap-oob=") {
				t.Error("error page repeats the message in a snackbar")
			}
		})
	}
}
