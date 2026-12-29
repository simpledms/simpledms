package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
)

func TestOwnersCanEditUsers(t *testing.T) {
	h := newActionTestHarness(t)
	f := newMCPFixtureWithWrites(t, h, "edit-user")
	tenantID := f.tenant.PublicID.String()
	usersURL := route.ManageUsersOfTenant(tenantID)
	inTenant := func(fn func(tc *ctxx.TenantContext)) {
		t.Helper()
		if err := withTenantContext(t, h, f.account, f.tenant, f.db, func(
			_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
		) error {
			fn(tc)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	response := f.browserAt(usersURL, h.actions.ManageTenantUsers.CreateUserCmd.Endpoint(), confirmedForm(url.Values{
		"Role": {"User"}, "Email": {"member@example.com"}, "FirstName": {"Old"}, "LastName": {"Name"},
		"Language": {"English"},
	}))
	if response.Code != http.StatusOK {
		t.Fatalf("create user: %d %s", response.Code, response.Body.String())
	}
	var memberID, ownID string
	inTenant(func(tc *ctxx.TenantContext) {
		memberID = tc.TTx.User.Query().Where(user.Email(entx.NewCIText("member@example.com"))).
			OnlyX(tc).PublicID.String()
		ownID = tc.User.PublicID.String()
	})
	edit := func(userID, role, firstName string) int {
		return f.browserAt(usersURL, h.actions.ManageTenantUsers.EditUserCmd.Endpoint(), confirmedForm(url.Values{
			"UserID": {userID}, "Role": {role}, "FirstName": {firstName}, "LastName": {"Name"},
		})).Code
	}
	// The organization database and the main database both hold the role and the name.
	assertMember := func(role tenantrole.TenantRole, firstName string) {
		t.Helper()
		inTenant(func(tc *ctxx.TenantContext) {
			userx := tc.TTx.User.Query().Where(user.Email(entx.NewCIText("member@example.com"))).
				OnlyX(tc)
			accountx := tc.MainTx.Account.Query().
				Where(account.Email(entx.NewCIText("member@example.com"))).OnlyX(tc)
			assignment := tc.MainTx.TenantAccountAssignment.Query().
				Where(tenantaccountassignment.AccountID(accountx.ID)).OnlyX(tc)
			if userx.Role != role || assignment.Role != role {
				t.Errorf("roles = %s and %s, want %s", userx.Role, assignment.Role, role)
			}
			if userx.FirstName != firstName || accountx.FirstName != firstName {
				t.Errorf("names = %q and %q, want %q", userx.FirstName, accountx.FirstName, firstName)
			}
		})
	}

	if code := edit(memberID, "Owner", "New"); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	assertMember(tenantrole.Owner, "New")
	if code := edit(memberID, "User", "New"); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	assertMember(tenantrole.User, "New")

	t.Run("own name but not own role", func(t *testing.T) {
		if code := edit(ownID, "Owner", "Renamed"); code != http.StatusOK {
			t.Errorf("change own name: status = %d", code)
		}
		if code := edit(ownID, "User", "Renamed"); code != http.StatusConflict {
			t.Errorf("change own role: status = %d, want 409", code)
		}
	})
	t.Run("not as a regular user", func(t *testing.T) {
		inTenant(func(tc *ctxx.TenantContext) {
			tc.User.Update().SetRole(tenantrole.User).ExecX(tc)
		})
		if code := edit(memberID, "Owner", "Hacked"); code != http.StatusForbidden {
			t.Errorf("status = %d, want 403", code)
		}
		assertMember(tenantrole.User, "New")
	})
}

func TestOwnersCanRenameTheOrganization(t *testing.T) {
	h := newActionTestHarness(t)
	h.router.RegisterPage(
		route.OrganizationSettingsRoute(), h.actions.Dashboard.OrganizationSettingsPage.Handler,
	)
	f := newMCPFixtureWithWrites(t, h, "rename-organization")
	settingsURL := route.OrganizationSettings(f.tenant.PublicID.String())
	rename := func(name string) int {
		return f.browserAt(settingsURL, h.actions.Dashboard.RenameOrganizationCmd.Endpoint(),
			url.Values{"Name": {name}}).Code
	}

	if code := rename("  Tallwren AG "); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	assertContains(t, f.get(settingsURL), "Tallwren AG")
	if code := rename("   "); code != http.StatusBadRequest {
		t.Errorf("empty name: status = %d, want 400", code)
	}
	name := h.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), f.tenant.ID).Name
	if name != "Tallwren AG" {
		t.Errorf("name = %q", name)
	}
}

// The hosted service limits how many users an organization can create in a day. Self-hosted servers
// send emails with their own mail server.
func TestSelfHostedOrganizationCanCreateManyUsersPerDay(t *testing.T) {
	h := newActionTestHarnessWithSaaS(t, false)
	f := newMCPFixtureWithWrites(t, h, "many-users")
	usersURL := route.ManageUsersOfTenant(f.tenant.PublicID.String())
	for index := range 21 {
		response := f.browserAt(
			usersURL,
			h.actions.ManageTenantUsers.CreateUserCmd.Endpoint(),
			confirmedForm(url.Values{
				"Role": {"User"}, "Email": {fmt.Sprintf("member-%d@example.com", index)},
				"FirstName": {"New"}, "LastName": {"Member"}, "Language": {"English"},
			}),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("user %d: %d %s", index+1, response.Code, response.Body.String())
		}
	}
}
