package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// The Spaces to upload into are listed in the same order as in the navigation rail:
// organizations by name, and within each organization the Spaces by name.
func TestSelectSpacePageListsSpacesSortedByOrganizationAndSpaceName(t *testing.T) {
	harness := newActionTestHarness(t)
	harness.router.RegisterPage(
		route.SelectSpaceRoute(true), harness.actions.OpenFile.SelectSpacePage.Handler,
	)
	accountx, otherTenant, otherTenantDB := setUpAccountWithSpaceInTwoTenants(
		t, harness, "select-space-order",
	)

	ownTenant := harness.mainDB.ReadOnlyConn.Tenant.Query().
		Where(tenant.Name("Own Org")).
		OnlyX(context.Background())
	ownTenantDB, ok := harness.tenantDBs.Load(ownTenant.ID)
	if !ok {
		t.Fatal("expected tenant db of Own Org")
	}
	// sorts before "Own Space", which was created first
	ownMainTx, ownTenantTx, ownCtx := newTenantContext(
		t, harness, accountx, ownTenant, ownTenantDB,
	)
	createSpaceViaCmd(t, harness.actions, ownCtx, "Alpha Space")
	commitTestTxs(t, ownMainTx, ownTenantTx)

	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	otherSpace := otherTenantDB.ReadOnlyConn.Space.Query().
		Where(space.Name("Other Space")).
		OnlyX(ctx)
	ownSpaces := ownTenantDB.ReadOnlyConn.Space.Query().AllX(ctx)
	ownSpaceIDs := map[string]string{}
	for _, spacex := range ownSpaces {
		ownSpaceIDs[spacex.Name] = spacex.PublicID.String()
	}
	want := []string{
		consumeUploadsEndpointForTest(otherTenant, otherSpace.PublicID.String()),
		consumeUploadsEndpointForTest(ownTenant, ownSpaceIDs["Alpha Space"]),
		consumeUploadsEndpointForTest(ownTenant, ownSpaceIDs["Own Space"]),
	}

	session := createSessionForAccountForRulesTest(t, harness, accountx.ID)
	cookie := &http.Cookie{Name: cookiex.SessionCookieName(), Value: session, Path: "/"}
	consumeURLPattern := regexp.MustCompile(`hx-post="(/-/org/[^"]+/inbox/consume-uploads)"`)

	// organizations come from a map, whose iteration order Go randomises; repeated requests
	// make an unsorted organization order show up
	for range 20 {
		req := httptest.NewRequest(http.MethodGet, "/open-file/select-space/token", nil)
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("expected status %d, got %d: %s", http.StatusOK, rr.Code, rr.Body.String())
		}

		var got []string
		for _, match := range consumeURLPattern.FindAllStringSubmatch(rr.Body.String(), -1) {
			got = append(got, match[1])
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("expected Spaces in order\n%v\ngot\n%v", want, got)
		}
	}
}

// The page names organizations only beside each Space, so "No Spaces available yet." cannot be
// told apart per organization. It is shown once, and only when there is no Space to upload into.
func TestSelectSpacePageShowsNoSpacesMessageOnceAndOnlyWithoutSpaces(t *testing.T) {
	harness := newActionTestHarness(t)
	harness.router.RegisterPage(
		route.SelectSpaceRoute(true), harness.actions.OpenFile.SelectSpacePage.Handler,
	)

	accountx, ownTenant := signUpAccount(t, harness, "select-space-empty-member@example.com")
	ownTenantDB := initTenantDB(t, harness, ownTenant)
	otherOwner, otherTenant := signUpAccount(t, harness, "select-space-empty-owner@example.com")
	otherTenantDB := initTenantDB(t, harness, otherTenant)
	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(otherTenant.ID).
		SetAccountID(accountx.ID).
		SetRole(tenantrole.User).
		SetIsDefault(false).
		SaveX(context.Background())
	otherMainTx, otherTenantTx, otherCtx := newTenantContext(
		t, harness, otherOwner, otherTenant, otherTenantDB,
	)
	otherTenantTx.User.Create().
		SetAccountID(accountx.ID).
		SetRole(tenantrole.User).
		SetEmail(accountx.Email).
		SetFirstName(accountx.FirstName).
		SetLastName(accountx.LastName).
		SaveX(otherCtx)
	commitTestTxs(t, otherMainTx, otherTenantTx)

	session := createSessionForAccountForRulesTest(t, harness, accountx.ID)
	cookie := &http.Cookie{Name: cookiex.SessionCookieName(), Value: session, Path: "/"}
	countNoSpacesMessages := func() int {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/open-file/select-space/token", nil)
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		harness.router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("expected status %d, got %d: %s", http.StatusOK, rr.Code, rr.Body.String())
		}
		return strings.Count(rr.Body.String(), "No Spaces available yet.")
	}

	if got := countNoSpacesMessages(); got != 1 {
		t.Fatalf("expected one no-Spaces message for two organizations without Spaces, got %d", got)
	}

	ownMainTx, ownTenantTx, ownCtx := newTenantContext(
		t, harness, accountx, ownTenant, ownTenantDB,
	)
	createSpaceViaCmd(t, harness.actions, ownCtx, "Own Space")
	commitTestTxs(t, ownMainTx, ownTenantTx)

	if got := countNoSpacesMessages(); got != 0 {
		t.Fatalf("expected no no-Spaces message once a Space is listed, got %d", got)
	}
}
