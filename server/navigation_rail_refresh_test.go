package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// The navigation rail reloads itself from the current page when Spaces or the account change,
// see NewNavigationRail. The response holds only the rail, not the whole page again.
func TestNavigationRailRefreshRendersOnlyTheRail(t *testing.T) {
	harness := newActionTestHarness(t)
	harness.router.RegisterPage(route.SpacesRoute(), harness.actions.Dashboard.OrganizationPage.Handler)
	ownerAccount, tenantx := signUpAccount(t, harness, "navigation-rail-refresh@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	mainTx, tenantTx, tenantCtx := newTenantContext(t, harness, ownerAccount, tenantx, tenantDB)
	createSpaceViaCmd(t, harness.actions, tenantCtx, "Archive")
	if err := mainTx.Commit(); err != nil {
		_ = tenantTx.Rollback()
		t.Fatalf("commit main tx: %v", err)
	}
	if err := tenantTx.Commit(); err != nil {
		t.Fatalf("commit tenant tx: %v", err)
	}
	session := createSessionForAccountForRulesTest(t, harness, ownerAccount.ID)

	for _, tc := range []struct {
		name          string
		url           string
		session       string
		pageOnlyMarks []string
		railMarks     []string
	}{
		// MainLayout; the rail's Space selector lists the new Space
		{name: "organization page", url: route.SpacesRoot(tenantx.PublicID.String()), session: session,
			pageOnlyMarks: []string{`id="spaceCards"`, `id="innerContent"`}, railMarks: []string{"Archive"}},
		// NarrowLayout
		{name: "sign-in page", url: "/", pageOnlyMarks: []string{`id="innerContent"`, `type="password"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refresh := serveNavigationRailRequest(harness, tc.url, tc.session, true)
			if refresh.Code != http.StatusOK {
				t.Fatalf("rail refresh returned status %d", refresh.Code)
			}
			body := refresh.Body.String()
			for _, mark := range append(tc.railMarks, `id="navigationRailAndBar"`) {
				if !strings.Contains(body, mark) {
					t.Fatalf("rail refresh misses %s: %s", mark, body)
				}
			}
			for _, mark := range tc.pageOnlyMarks {
				if strings.Contains(body, mark) {
					t.Fatalf("rail refresh renders the page (%s)", mark)
				}
			}

			page := serveNavigationRailRequest(harness, tc.url, tc.session, false)
			for _, mark := range append(tc.pageOnlyMarks, `id="navigationRailAndBar"`) {
				if !strings.Contains(page.Body.String(), mark) {
					t.Fatalf("other HTMX requests of the page miss %s", mark)
				}
			}
		})
	}
}

// serveNavigationRailRequest sends the request the rail sends to reload itself, or, if
// isRailRefresh is false, a request for the page content like a navigation.
func serveNavigationRailRequest(
	harness *actionTestHarness,
	url string,
	session string,
	isRailRefresh bool,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, url, nil)
	if session != "" {
		req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
	}
	req.Header.Set("HX-Request", "true")
	if isRailRefresh {
		req.Header.Set("HX-Trigger", "navigationRailAndBar")
		req.Header.Set("HX-Target", "navigationRailAndBar")
	} else {
		req.Header.Set("HX-Target", "content")
	}
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	return rr
}
