package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// The Dashboard of an account in an organization is the organization's page; only accounts
// without one see the Dashboard page itself.
func TestDashboardLeadsToTheDefaultOrganizationPage(t *testing.T) {
	harness := newActionTestHarness(t)
	harness.router.RegisterPage(route.DashboardRoute(), harness.actions.Dashboard.DashboardPage.Handler)
	ownerAccount, tenantx := signUpAccount(t, harness, "dashboard-default-org@example.com")
	initTenantDB(t, harness, tenantx)
	organizationPage := route.SpacesRoot(tenantx.PublicID.String())

	rr := serveOrganizationPageRequest(t, harness, ownerAccount.ID, route.Dashboard(), false)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != organizationPage {
		t.Fatalf("expected a redirect to %s, got %d %q", organizationPage, rr.Code, rr.Header().Get("Location"))
	}
	rr = serveOrganizationPageRequest(t, harness, ownerAccount.ID, route.Dashboard(), true)
	if got := rr.Header().Get("HX-Redirect"); got != organizationPage {
		t.Fatalf("expected an HTMX redirect to %s, got %q", organizationPage, got)
	}

	// an organization that is not initialized yet has no page
	createAccount(t, harness.mainDB, "dashboard-no-org@example.com", "supersecret")
	_, mainCtx, rollback := newNavigationRailMainContext(t, harness, "dashboard-no-org@example.com")
	accountID := mainCtx.MainCtx().Account.ID
	rollback()
	pendingTenant := createTenantWithPasskeyPolicy(t, harness.mainDB, "Pending AG", false, false)
	assignAccountToTenant(t, harness.mainDB, pendingTenant.ID, accountID, tenantrole.Owner, true)
	rr = serveOrganizationPageRequest(t, harness, accountID, route.Dashboard(), false)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Not initialized") {
		t.Fatalf("expected the Dashboard page for an account without organization page, got %d %q",
			rr.Code, rr.Header().Get("Location"))
	}
}

// The organization's page, headed Dashboard, shows the open account tasks and the Spaces,
// filtered by the search field's query.
func TestOrganizationPageListsSpacesFilteredBySearch(t *testing.T) {
	harness := newActionTestHarness(t)
	harness.router.RegisterPage(route.SpacesRoute(), harness.actions.Dashboard.OrganizationPage.Handler)
	ownerAccount, tenantx := signUpAccount(t, harness, "organization-page@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	organizationPage := route.SpacesRoot(tenantx.PublicID.String())

	// organizations start without Spaces
	body := serveOrganizationPageRequest(t, harness, ownerAccount.ID, organizationPage, false).Body.String()
	for _, want := range []string{"Dashboard", `name="SearchQuery"`, "Create your first Space", "Set password now"} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected the organization page to contain %q", want)
		}
	}

	mainTx, tenantTx, tenantCtx := newTenantContext(t, harness, ownerAccount, tenantx, tenantDB)
	createSpaceViaCmd(t, harness.actions, tenantCtx, "Archive")
	createSpaceViaCmd(t, harness.actions, tenantCtx, "Docs")
	if err := mainTx.Commit(); err != nil {
		_ = tenantTx.Rollback()
		t.Fatalf("commit main tx: %v", err)
	}
	if err := tenantTx.Commit(); err != nil {
		t.Fatalf("commit tenant tx: %v", err)
	}

	for _, tc := range []struct {
		query      string
		want       []string
		wantAbsent []string
	}{
		{query: "", want: []string{"Archive", "Docs"}, wantAbsent: []string{"Create your first Space"}},
		{query: "do", want: []string{"Docs"}, wantAbsent: []string{"Archive"}},
		{query: "nothing", want: []string{"No matches found."}, wantAbsent: []string{"Archive", "Docs", "Create your first Space"}},
	} {
		body := serveOrganizationPageRequest(t, harness, ownerAccount.ID, organizationPage+"?q="+tc.query, false).Body.String()
		cards := body[strings.Index(body, `id="spaceCards"`):]
		for _, want := range tc.want {
			if !strings.Contains(cards, want) {
				t.Fatalf("query %q: expected %q", tc.query, want)
			}
		}
		for _, absent := range tc.wantAbsent {
			if strings.Contains(cards, absent) {
				t.Fatalf("query %q: expected no %q", tc.query, absent)
			}
		}
	}

	// typing in the search field reloads the cards with the query of the page URL
	session := createSessionForAccountForRulesTest(t, harness, ownerAccount.ID)
	req := httptest.NewRequest(http.MethodPost, harness.actions.Spaces.SpaceCardsPartial.Endpoint(), nil)
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", "https://localhost"+organizationPage+"?q=do")
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	if body := rr.Body.String(); rr.Code != http.StatusOK || !strings.Contains(body, "Docs") || strings.Contains(body, "Archive") {
		t.Fatalf("expected the search to reload only Docs, got %d", rr.Code)
	}
}

func serveOrganizationPageRequest(
	t *testing.T,
	harness *actionTestHarness,
	accountID int64,
	url string,
	isHTMX bool,
) *httptest.ResponseRecorder {
	t.Helper()
	session := createSessionForAccountForRulesTest(t, harness, accountID)
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
	if isHTMX {
		req.Header.Set("HX-Request", "true")
	}
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	return rr
}
