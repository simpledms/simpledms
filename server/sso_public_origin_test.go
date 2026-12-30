package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/ui/uix/route"
)

// Without a public origin, the setup could not succeed. The settings say so before the owner
// fills in the form.
func TestSSOSetupIsNotOfferedWithoutPublicOrigin(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", "")
	harness := newActionTestHarnessWithSaaS(t, true)
	if origin := harness.infra.SystemConfig().PublicOrigin(); origin != "" {
		t.Fatalf("expected no public origin, got %q", origin)
	}
	ownerAccount, tenantx := signUpAccount(t, harness, "sso-origin@example.com")
	tenantx.Update().SetPlan(plan.Pro).ExecX(t.Context())
	initTenantDB(t, harness, tenantx)
	harness.router.RegisterPage(
		route.OrganizationSettingsRoute(),
		harness.actions.Dashboard.OrganizationSettingsPage.Handler,
	)

	settings := getOrganizationUsagePage(
		t, harness, ownerAccount.ID, route.OrganizationSettings(tenantx.PublicID.String()), http.StatusOK,
	)
	if !strings.Contains(settings, "SSO requires a public origin.") ||
		strings.Contains(settings, "Set up SSO") {
		t.Fatal("the settings offer an SSO setup that cannot succeed")
	}
}
