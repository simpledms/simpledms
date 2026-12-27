package server

import (
	"net/http"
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
)

// Menus must not offer actions that the server rejects for the current user.
func TestMenusOfferOnlyPermittedActions(t *testing.T) {
	h := newActionTestHarness(t)
	h.router.RegisterPage(
		route.ManageUsersOfSpaceRoute(), h.actions.ManageSpaceUsers.ManageUsersOfSpacePage.Handler,
	)
	owner, tenantx := signUpAccount(t, h, "menu-owner@example.com")
	member := createTenantUser(t, h, tenantx, "menu-member@example.com", tenantrole.User)
	db := initTenantDB(t, h, tenantx)
	var spaceID string
	if err := withTenantContext(t, h, owner, tenantx, db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		memberUser := ensureTenantUserForAccount(t, tc, member, tenantrole.User)
		createSpaceViaCmd(t, h.actions, tc, "Docs")
		docs := tc.TTx.Space.Query().Where(space.Name("Docs")).OnlyX(tc)
		spaceID = docs.PublicID.String()
		return spacemodel.NewSpace(docs).AssignUser(
			ctxx.NewSpaceContext(tc, docs), memberUser.PublicID.String(), spacerole.User,
		)
	}); err != nil {
		t.Fatal(err)
	}
	tenantID := tenantx.PublicID.String()

	t.Run("only organization owners edit and delete Spaces", func(t *testing.T) {
		session := createSessionForAccountForRulesTest(t, h, member.ID)
		menu := serveSpaceContextMenuRequest(h, session, route.SpacesRoot(tenantID), spaceID)
		if menu.Code != http.StatusOK {
			t.Fatalf("status = %d", menu.Code)
		}
		for _, endpoint := range []string{
			h.actions.Spaces.EditSpaceCmd.Endpoint(), h.actions.Spaces.DeleteSpaceCmd.Endpoint(),
		} {
			if strings.Contains(menu.Body.String(), endpoint) {
				t.Errorf("menu of a member offers %s", endpoint)
			}
		}
	})

	t.Run("Space owners cannot unassign themselves", func(t *testing.T) {
		page := serveOrganizationPageRequest(
			t, h, owner.ID, route.ManageUsersOfSpace(tenantID, spaceID), false,
		).Body.String()
		endpoint := h.actions.ManageSpaceUsers.UnassignUserFromSpaceCmd.Endpoint()
		if got := strings.Count(page, endpoint); got != 1 {
			t.Errorf("page offers %d users to unassign, want only the other user", got)
		}
	})
}
