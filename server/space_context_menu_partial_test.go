package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/model/main/common/spacerole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	spacemodel "github.com/simpledms/simpledms/model/tenant/space"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// Space cards load their context menu when it opens, so the organization page doesn't render
// a menu per Space. The menu is only available for Spaces the user can access.
func TestSpaceCardsLoadContextMenuOnOpen(t *testing.T) {
	harness := newActionTestHarness(t)
	harness.router.RegisterPage(route.SpacesRoute(), harness.actions.Dashboard.OrganizationPage.Handler)
	ownerAccount, tenantx := signUpAccount(t, harness, "space-card-menu@example.com")
	memberAccount := createTenantUser(t, harness, tenantx, "space-card-menu-member@example.com", tenantrole.User)
	tenantDB := initTenantDB(t, harness, tenantx)
	var spaceID, memberSpaceID string
	if err := withTenantContext(t, harness, ownerAccount, tenantx, tenantDB, func(
		_ *entmain.Tx, _ *enttenant.Tx, tenantCtx *ctxx.TenantContext,
	) error {
		memberUser := ensureTenantUserForAccount(t, tenantCtx, memberAccount, tenantrole.User)
		createSpaceViaCmd(t, harness.actions, tenantCtx, "Archive")
		spaceID = tenantCtx.TTx.Space.Query().Where(space.Name("Archive")).OnlyX(tenantCtx).PublicID.String()
		createSpaceViaCmd(t, harness.actions, tenantCtx, "Docs")
		docs := tenantCtx.TTx.Space.Query().Where(space.Name("Docs")).OnlyX(tenantCtx)
		memberSpaceID = docs.PublicID.String()
		return spacemodel.NewSpace(docs).AssignUser(
			ctxx.NewSpaceContext(tenantCtx, docs), memberUser.PublicID.String(), spacerole.User,
		)
	}); err != nil {
		t.Fatal(err)
	}
	organizationPage := route.SpacesRoot(tenantx.PublicID.String())
	spacesActions := harness.actions.Spaces
	menuEndpoint := spacesActions.SpaceContextMenuPartial.Endpoint()

	page := serveOrganizationPageRequest(t, harness, ownerAccount.ID, organizationPage, false).Body.String()
	if !strings.Contains(page, menuEndpoint) {
		t.Fatalf("Space cards do not load their context menu from %s", menuEndpoint)
	}
	for _, eager := range []string{spacesActions.DeleteSpaceCmd.Endpoint(), spacesActions.EditSpaceCmd.Endpoint()} {
		if strings.Contains(page, eager) {
			t.Fatalf("Space cards render their context menu items eagerly (%s)", eager)
		}
	}

	ownerSession := createSessionForAccountForRulesTest(t, harness, ownerAccount.ID)
	menu := serveSpaceContextMenuRequest(harness, ownerSession, organizationPage, spaceID)
	if menu.Code != http.StatusOK {
		t.Fatalf("context menu returned status %d: %s", menu.Code, menu.Body.String())
	}
	if !strings.Contains(menu.Body.String(), spacesActions.DeleteSpaceCmd.Endpoint()) ||
		!strings.Contains(menu.Body.String(), spaceID) {
		t.Fatalf("context menu misses the Space's actions: %s", menu.Body.String())
	}

	unknown := serveSpaceContextMenuRequest(harness, ownerSession, organizationPage, "unknown-space")
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("context menu of an unknown Space returned status %d", unknown.Code)
	}

	// the member is assigned to Docs, not to Archive
	memberSession := createSessionForAccountForRulesTest(t, harness, memberAccount.ID)
	accessible := serveSpaceContextMenuRequest(harness, memberSession, organizationPage, memberSpaceID)
	if accessible.Code != http.StatusOK || !strings.Contains(accessible.Body.String(), memberSpaceID) {
		t.Fatalf("context menu of the member's Space returned status %d", accessible.Code)
	}
	inaccessible := serveSpaceContextMenuRequest(harness, memberSession, organizationPage, spaceID)
	if inaccessible.Code != http.StatusNotFound {
		t.Fatalf("context menu of an inaccessible Space returned status %d", inaccessible.Code)
	}
}

func serveSpaceContextMenuRequest(
	harness *actionTestHarness,
	session string,
	currentURL string,
	spaceID string,
) *httptest.ResponseRecorder {
	form := url.Values{"SpaceID": {spaceID}}
	req := httptest.NewRequest(
		http.MethodPost,
		harness.actions.Spaces.SpaceContextMenuPartial.Endpoint(),
		strings.NewReader(form.Encode()),
	)
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", "https://localhost"+currentURL)
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	return rr
}
