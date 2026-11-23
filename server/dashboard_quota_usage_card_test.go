package server

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/db/enttenant/user"
)

// The quota label opens its own tenant transaction. A tenant user deleted after the request's
// transaction started makes the label unavailable instead of failing the dashboard.
func TestDashboardGridsShowUnavailableQuotaForUserDeletedAfterRequestStarted(t *testing.T) {
	harness := newActionTestHarnessWithSaaS(t, true)
	accountx, tenantx := signUpAccount(t, harness, "dashboard-quota-deleted-user@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	spaceCtx := newReadOnlySpaceContextAfterCreatingSpace(t, harness, accountx, tenantx, tenantDB)
	tenantCtx := spaceCtx.TenantCtx()

	tenantDB.ReadWriteConn.User.Update().
		Where(user.AccountID(accountx.ID)).
		SetDeletedAt(time.Now()).
		ExecX(privacy.DecisionContext(context.Background(), privacy.Allow))

	grids, err := harness.actions.Dashboard.DashboardCardsPartial.DashboardGrids(tenantCtx)
	if err != nil {
		t.Fatalf("dashboard grids: %v", err)
	}
	var quotaHeadlines []string
	for _, grid := range grids {
		cards, ok := grid.Children.([]*widget.Card)
		if !ok {
			continue
		}
		for _, card := range cards {
			if card.Subhead != nil && card.Subhead.String(tenantCtx) == "Quota usage" {
				quotaHeadlines = append(quotaHeadlines, card.Headline.Text.String(tenantCtx))
			}
		}
	}
	if len(quotaHeadlines) != 1 || quotaHeadlines[0] != "Unavailable" {
		t.Fatalf("expected one unavailable quota usage card, got %v", quotaHeadlines)
	}
}
