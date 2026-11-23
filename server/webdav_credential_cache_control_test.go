package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// The credential list and the create form are not cached, like their MCP counterparts.
func TestWebDAVCredentialPageAndCreateFormDisableCaching(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", "")
	h := newActionTestHarness(t)
	accountx, tenantx := signUpAccount(t, h, "webdav-cache-control@example.com")
	initTenantDB(t, h, tenantx)
	h.router.RegisterPage(
		route.WebDAVCredentialsRoute(),
		h.actions.Dashboard.WebDAVCredentialsPage.Handler,
	)
	session := createSessionForAccountForRulesTest(t, h, accountx.ID)

	for name, req := range map[string]*http.Request{
		"page": httptest.NewRequest(http.MethodGet, "/dashboard/webdav-credentials/", nil),
		"create form": newWebDAVCredentialRequest(
			h.actions.Dashboard.CreateWebDAVCredentialCmd.FormEndpoint()+"?wrapper=dialog",
			url.Values{},
		),
		"list partial": newWebDAVCredentialRequest(
			h.actions.Dashboard.WebDAVCredentialListPartial.Endpoint(),
			url.Values{},
		),
	} {
		req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
		rr := httptest.NewRecorder()
		h.router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: expected OK, got %d", name, rr.Code)
		}
		if got := rr.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: expected Cache-Control no-store, got %q", name, got)
		}
	}
}
