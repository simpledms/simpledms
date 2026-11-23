package server

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
)

// The account heading names the owning organization only while that assignment is active.
func TestDashboardAccountHeadingNamesOnlyActiveOwningTenant(t *testing.T) {
	testCases := []struct {
		name        string
		deactivate  func(*actionTestHarness, *entmain.Account, *entmain.Tenant)
		wantHeading string
	}{
		{
			name:        "active",
			deactivate:  func(*actionTestHarness, *entmain.Account, *entmain.Tenant) {},
			wantHeading: "Account «heading-active@example.com», owned by «Owning Org»",
		},
		{
			name: "expired",
			deactivate: func(
				harness *actionTestHarness,
				accountx *entmain.Account,
				tenantx *entmain.Tenant,
			) {
				harness.mainDB.ReadWriteConn.TenantAccountAssignment.Update().
					Where(
						tenantaccountassignment.AccountID(accountx.ID),
						tenantaccountassignment.TenantID(tenantx.ID),
					).
					SetExpiresAt(time.Now().Add(-time.Minute)).
					ExecX(privacy.DecisionContext(context.Background(), privacy.Allow))
			},
			wantHeading: "Account «heading-expired@example.com»",
		},
		{
			name: "tenant-deleted",
			deactivate: func(
				harness *actionTestHarness,
				accountx *entmain.Account,
				tenantx *entmain.Tenant,
			) {
				harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(tenantx.ID).
					SetDeletedAt(time.Now()).
					SetDeletedBy(accountx.ID).
					ExecX(context.Background())
			},
			wantHeading: "Account «heading-tenant-deleted@example.com»",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newActionTestHarness(t)
			accountx, tenantx := signUpAccount(t, harness, "heading-"+testCase.name+"@example.com")
			tenantx = harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(tenantx.ID).
				SetName("Owning Org").
				SaveX(context.Background())
			testCase.deactivate(harness, accountx, tenantx)

			var heading string
			err := withMainContext(t, harness, accountx, func(
				_ *entmain.Tx,
				mainCtx *ctxx.MainContext,
			) error {
				grids, err := harness.actions.Dashboard.DashboardCardsPartial.AccountGrids(mainCtx)
				if err != nil {
					return err
				}
				heading = grids[0].Heading.Text.String(mainCtx)
				return nil
			})
			if err != nil {
				t.Fatalf("account grids: %v", err)
			}
			if heading != testCase.wantHeading {
				t.Fatalf("expected heading %q, got %q", testCase.wantHeading, heading)
			}
		})
	}
}
