package server

import (
	"context"
	"reflect"
	"sort"
	"testing"
	"time"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/main/common/spacerole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
)

// An organization the router refuses to enter is not listed as a destination either.
func TestAccountSpacesByTenantSkipsTenantWithDeletedTenantUser(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, otherTenant, otherTenantDB := setUpAccountWithSpaceInTwoTenants(
		t, harness, "spaces-deleted-tenant-user",
	)

	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	otherTenantDB.ReadWriteConn.User.Update().
		Where(user.AccountID(accountx.ID)).
		SetDeletedAt(time.Now()).
		ExecX(ctx)

	got := accountSpaceNamesByTenantName(t, harness, accountx)
	want := map[string][]string{"Own Org": {"Own Space"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf(
			"expected only %v after tenant user in %q was deleted, got %v",
			want, otherTenant.Name, got,
		)
	}
}

// Same rule as execution.ScopeResolver: an expired assignment grants no access.
func TestAccountSpacesByTenantOmitsTenantWithExpiredAssignment(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, otherTenant, _ := setUpAccountWithSpaceInTwoTenants(
		t, harness, "spaces-expired-assignment",
	)

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Update().
		Where(
			tenantaccountassignment.AccountID(accountx.ID),
			tenantaccountassignment.TenantID(otherTenant.ID),
		).
		SetExpiresAt(time.Now().Add(-time.Minute)).
		ExecX(privacy.DecisionContext(context.Background(), privacy.Allow))

	got := accountSpaceNamesByTenantName(t, harness, accountx)
	want := map[string][]string{"Own Org": {"Own Space"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf(
			"expected only %v after assignment to %q expired, got %v",
			want, otherTenant.Name, got,
		)
	}
}

// setUpAccountWithSpaceInTwoTenants returns an account that owns "Own Org" with "Own Space"
// and is a member of "Other Space" in the other tenant, and asserts that both are listed.
func setUpAccountWithSpaceInTwoTenants(
	t *testing.T,
	harness *actionTestHarness,
	prefix string,
) (*entmain.Account, *entmain.Tenant, *sqlx.TenantDB) {
	t.Helper()

	accountx, ownTenant := signUpAccount(t, harness, prefix+"-member@example.com")
	ownTenant = harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(ownTenant.ID).
		SetName("Own Org").
		SaveX(context.Background())
	ownTenantDB := initTenantDB(t, harness, ownTenant)
	ownMainTx, ownTenantTx, ownCtx := newTenantContext(
		t, harness, accountx, ownTenant, ownTenantDB,
	)
	createSpaceViaCmd(t, harness.actions, ownCtx, "Own Space")
	commitTestTxs(t, ownMainTx, ownTenantTx)

	otherOwner, otherTenant := signUpAccount(t, harness, prefix+"-other-owner@example.com")
	otherTenant = harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(otherTenant.ID).
		SetName("Other Org").
		SaveX(context.Background())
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
	createSpaceViaCmd(t, harness.actions, otherCtx, "Other Space")
	spacex := otherTenantTx.Space.Query().Where(space.Name("Other Space")).OnlyX(otherCtx)
	memberUser := otherTenantTx.User.Create().
		SetAccountID(accountx.ID).
		SetRole(tenantrole.User).
		SetEmail(accountx.Email).
		SetFirstName(accountx.FirstName).
		SetLastName(accountx.LastName).
		SaveX(otherCtx)
	otherTenantTx.SpaceUserAssignment.Create().
		SetSpaceID(spacex.ID).
		SetUserID(memberUser.ID).
		SetRole(spacerole.User).
		SaveX(ctxx.NewSpaceContext(otherCtx, spacex))
	commitTestTxs(t, otherMainTx, otherTenantTx)

	got := accountSpaceNamesByTenantName(t, harness, accountx)
	want := map[string][]string{"Own Org": {"Own Space"}, "Other Org": {"Other Space"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected setup to list %v, got %v", want, got)
	}

	return accountx, otherTenant, otherTenantDB
}

func accountSpaceNamesByTenantName(
	t *testing.T,
	harness *actionTestHarness,
	accountx *entmain.Account,
) map[string][]string {
	t.Helper()

	namesByTenant := make(map[string][]string)
	err := withMainContext(t, harness, accountx, func(
		_ *entmain.Tx,
		mainCtx *ctxx.MainContext,
	) error {
		spacesByTenant, err := mainCtx.ReadOnlyAccountSpacesByTenant(mainCtx)
		if err != nil {
			return err
		}
		for tenantx, spaces := range spacesByTenant {
			names := []string{}
			for _, spacex := range spaces {
				names = append(names, spacex.Name)
			}
			sort.Strings(names)
			namesByTenant[tenantx.Name] = names
		}
		return nil
	})
	if err != nil {
		t.Fatalf("list account spaces by tenant: %v", err)
	}
	return namesByTenant
}
