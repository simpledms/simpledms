package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/systemstatus"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/httpx"
)

// The collapsed rail has no selector, thus it lists the sections Dashboard, Account, and
// System; the expanded rail offers them in its selector instead.
func TestNavigationRailDashboardSectionOffersSectionsAsCollapsedDestinations(t *testing.T) {
	harness := newActionTestHarness(t)

	createAccountWithRole(t, harness.mainDB, "rail-user@example.com", "supersecret", mainrole.User)
	_, userCtx, userRollback := newNavigationRailMainContext(t, harness, "rail-user@example.com")
	defer userRollback()

	userRail := partial2.NewNavigationRail(userCtx, harness.infra, "dashboard", nil)
	assertNavigationRailLabels(t, userRail.CollapsedItems(), "Dashboard", "Account")
	assertNavigationRailLabels(t, userRail.ExpandedItems())
	assertNavigationRailItemActive(t, userRail.CollapsedItems(), "Dashboard")
	selector := requireSectionSelector(t, userRail, "Dashboard")
	if !selector.IsActive {
		t.Fatal("expected the Dashboard selector to stand for the active dashboard")
	}
	assertSectionSelectorOptions(t, userRail, userCtx, "Dashboard", "Account")
	assertNavigationRailLabelsContain(t, userRail.FooterItems, "Sign out", "About SimpleDMS")

	createAccountWithRole(t, harness.mainDB, "rail-admin@example.com", "supersecret", mainrole.Admin)
	_, adminCtx, adminRollback := newNavigationRailMainContext(t, harness, "rail-admin@example.com")
	defer adminRollback()

	adminRail := partial2.NewNavigationRail(adminCtx, harness.infra, "dashboard", nil)
	assertNavigationRailLabels(t, adminRail.CollapsedItems(), "Dashboard", "Account", "System")
	assertNavigationRailLabels(t, adminRail.ExpandedItems())
	assertSectionSelectorOptions(t, adminRail, adminCtx, "Dashboard", "Account", "System")
}

func TestNavigationRailPagesOutsideASectionBelongToTheDashboardSection(t *testing.T) {
	harness := newActionTestHarness(t)

	createAccount(t, harness.mainDB, "rail-about@example.com", "supersecret")
	_, mainCtx, rollback := newNavigationRailMainContext(t, harness, "rail-about@example.com")
	defer rollback()

	rail := partial2.NewNavigationRail(mainCtx, harness.infra, "about", nil)
	selector := requireSectionSelector(t, rail, "Dashboard")
	if selector.IsActive {
		t.Fatal("expected the Dashboard selector to be inactive on About")
	}
	assertNavigationRailItemActive(t, rail.FooterItems, "About SimpleDMS")
}

func TestNavigationRailAccountSectionListsCredentials(t *testing.T) {
	harness := newActionTestHarness(t)

	createAccountWithRole(t, harness.mainDB, "rail-account@example.com", "supersecret", mainrole.Admin)
	_, mainCtx, rollback := newNavigationRailMainContext(t, harness, "rail-account@example.com")
	defer rollback()

	rail := partial2.NewNavigationRail(mainCtx, harness.infra, "webdav-credentials", nil)
	assertNavigationRailLabels(t, rail.CollapsedItems(), "Dashboard", "Account", "WebDAV", "MCP", "System")
	assertNavigationRailLabels(t, rail.ExpandedItems(), "WebDAV", "MCP")
	assertNavigationRailItemActive(t, rail.ExpandedItems(), "WebDAV")
	if requireSectionSelector(t, rail, "Account").IsActive {
		t.Fatal("expected the Account selector to be inactive on WebDAV")
	}

	accountRail := partial2.NewNavigationRail(mainCtx, harness.infra, "account", nil)
	assertNavigationRailItemActive(t, accountRail.CollapsedItems(), "Account")
	if !requireSectionSelector(t, accountRail, "Account").IsActive {
		t.Fatal("expected the Account selector to stand for the active account page")
	}

	// MCP credentials require a full Session, see CreateMCPCredentialCmd.
	mainCtx.VisitorCtx().IsTemporarySession = true
	temporaryRail := partial2.NewNavigationRail(mainCtx, harness.infra, "account", nil)
	assertNavigationRailLabels(t, temporaryRail.ExpandedItems(), "WebDAV")
}

// The System page is the status page, thus the selector stands for it and the expanded rail
// lists Settings only.
func TestNavigationRailSystemSectionListsSettingsOnlyInExpandedRail(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "rail-status@example.com"
	createAccountWithRole(t, harness.mainDB, email, "supersecret", mainrole.Admin)
	_, adminCtx, adminRollback := newNavigationRailMainContext(t, harness, email)
	defer adminRollback()

	rail := partial2.NewNavigationRail(adminCtx, harness.infra, "system", nil)

	// the collapsed rail and the navigation bar list no System sub-pages, thus only System
	assertNavigationRailLabels(t, rail.CollapsedItems(), "Dashboard", "Account", "System")
	assertNavigationRailItemActive(t, rail.CollapsedItems(), "System")
	assertNavigationRailItemActive(t, rail.CompactNavigationItems(), "System")
	assertNavigationRailLabels(t, rail.ExpandedItems())
	assertNavigationRailLabels(t, rail.TopItems, "Settings")
	if rail.TopItems[0].HxGet != route2.SystemSettings() {
		t.Fatalf("expected Settings to open the system settings, got %q", rail.TopItems[0].HxGet)
	}
	if !requireSectionSelector(t, rail, "System").IsActive {
		t.Fatal("expected the System selector to stand for the active status page")
	}

	settingsRail := partial2.NewNavigationRail(adminCtx, harness.infra, "system-settings", nil)
	assertNavigationRailItemActive(t, settingsRail.TopItems, "Settings")
	assertNavigationRailItemActive(t, settingsRail.CollapsedItems(), "System")
	if requireSectionSelector(t, settingsRail, "System").IsActive {
		t.Fatal("expected the System selector to be inactive on Settings")
	}
}

// The System selector stands for the status page, thus it carries the status badge in the
// expanded rail, like System in the collapsed rail. Warnings are problems like on the status
// page.
func TestNavigationRailSystemDestinationsCarryStatusProblemBadge(t *testing.T) {
	harness := newActionTestHarness(t)
	registerDashboardSplitPageRoutes(harness)

	email := "rail-status-badge@example.com"
	password := "supersecret"
	createAccountWithRole(t, harness.mainDB, email, password, mainrole.Admin)
	_, adminCtx, adminRollback := newNavigationRailMainContext(t, harness, email)
	defer adminRollback()

	rail := partial2.NewNavigationRail(adminCtx, harness.infra, "system", nil)
	if requireSectionSelector(t, rail, "System").HasSmallBadge {
		t.Fatal("expected no System selector badge without a status problem")
	}

	for _, level := range []systemstatus.StatusLevel{
		systemstatus.StatusLevelWarning,
		systemstatus.StatusLevelError,
	} {
		harness.infra.SetSystemStatusLevel(level)
		for _, active := range []string{"system", "system-settings"} {
			rail := partial2.NewNavigationRail(adminCtx, harness.infra, active, nil)
			if !requireSectionSelector(t, rail, "System").HasSmallBadge {
				t.Fatalf("expected a System selector badge on %q at level %d", active, level)
			}
			for _, item := range rail.CollapsedItems() {
				if item.Label == "System" && !item.HasSmallBadge {
					t.Fatalf("expected a collapsed System badge on %q at level %d", active, level)
				}
			}
		}
		// the dropdown's System entry carries it in other sections too
		for _, active := range []string{"system", "account"} {
			rail := partial2.NewNavigationRail(adminCtx, harness.infra, active, nil)
			if !requireSectionMenuItem(t, rail, adminCtx, "System").HasSmallBadge {
				t.Fatalf("expected a System dropdown badge on %q at level %d", active, level)
			}
			if requireSectionMenuItem(t, rail, adminCtx, "Account").HasSmallBadge {
				t.Fatalf("expected no Account dropdown badge on %q", active)
			}
		}
	}

	harness.infra.SetSystemStatusLevel(systemstatus.StatusLevelWarning)

	// the status page itself would check again, thus the settings page shows the rendering
	sessionCookie := signInAndGetSessionCookie(t, harness, email, password)
	req := httptest.NewRequest(http.MethodGet, route2.SystemSettings(), nil)
	req.AddCookie(sessionCookie)
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, rr.Code)
	}
	if !strings.Contains(rr.Body.String(), `aria-label="System, Warning"`) {
		t.Fatalf("expected the System selector to name its warning badge, body was: %s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `role="img" aria-label="Warning"`) {
		t.Fatalf("expected the System dropdown entry to name its warning badge, body was: %s", rr.Body.String())
	}
}

// A single organization leads the selector as Organization, without its name; there is no
// Spaces label without Spaces. Accounts with an organization have no Dashboard, pages outside
// a section lead to the organization instead.
func TestNavigationRailSelectorListsSingleOrganizationWithoutSpaces(t *testing.T) {
	harness := newActionTestHarness(t)

	_, tenantx := signUpAccount(t, harness, "rail-empty-org@example.com")
	initTenantDB(t, harness, tenantx)

	_, ownerCtx, rollback := newNavigationRailMainContext(t, harness, "rail-empty-org@example.com")
	defer rollback()

	rail := partial2.NewNavigationRail(ownerCtx, harness.infra, "dashboard", nil)
	selector := requireSectionSelector(t, rail, "Organization")
	if selector.IsActive || selector.NavigationAttrs.HxGet != route2.SpacesRoot(tenantx.PublicID.String()) {
		t.Fatalf("expected the selector to lead to the organization, got %q", selector.NavigationAttrs.HxGet)
	}
	assertSectionSelectorEntries(t, rail, ownerCtx, "Organization", "Account")
	assertNavigationRailLabels(t, rail.CollapsedItems(), "Organization", "Account")
	for _, item := range selector.Menu.Items {
		if item.Label.String(ownerCtx) == "Organization" &&
			item.HxGet != route2.SpacesRoot(tenantx.PublicID.String()) {
			t.Fatalf("expected Organization to open the Spaces page, got %q", item.HxGet)
		}
	}
	assertNavigationRailLabelsExcludeRecursive(t, rail.GetItems(), "Spaces", "Users", "Settings")
}

// With several organizations, Account and System lead the selector, followed by each
// organization's page and Spaces under its name. The collapsed rail leads to the default
// organization, which comes before the others by name.
func TestNavigationRailSelectorGroupsSeveralOrganizationsByName(t *testing.T) {
	harness := newActionTestHarness(t)

	accountx, firstTenant := signUpAccount(t, harness, "rail-two-orgs@example.com")
	_, secondTenant := signUpAccount(t, harness, "rail-second-org@example.com")
	initTenantDB(t, harness, firstTenant)
	initTenantDB(t, harness, secondTenant)
	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(secondTenant.ID).
		SetAccountID(accountx.ID).
		SetRole(tenantrole.User).
		SetIsDefault(false).
		SaveX(context.Background())
	// the selector orders organizations by name
	harness.mainDB.ReadWriteConn.Tenant.UpdateOne(secondTenant).SetName("Alpha AG").ExecX(context.Background())
	harness.mainDB.ReadWriteConn.Tenant.UpdateOne(firstTenant).SetName("Zeta AG").ExecX(context.Background())

	_, mainCtx, rollback := newNavigationRailMainContext(t, harness, "rail-two-orgs@example.com")
	defer rollback()

	rail := partial2.NewNavigationRail(mainCtx, harness.infra, "dashboard", nil)
	assertSectionSelectorEntries(t, rail, mainCtx,
		"Account", "# Alpha AG", "Organization", "# Zeta AG", "Organization")
	if home := rail.CollapsedItems()[0]; home.HxGet != route2.SpacesRoot(firstTenant.PublicID.String()) {
		t.Fatalf("expected the collapsed rail to lead to the default organization, got %q", home.HxGet)
	}
}

func TestNavigationRailOrganizationSectionListsUsageAndOwnerPages(t *testing.T) {
	harness := newActionTestHarness(t)

	_, tenantx := signUpAccount(t, harness, "rail-tenant-owner@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	tenantID := tenantx.PublicID.String()

	ownerCtx, ownerRollback := newNavigationRailTenantContext(t, harness, "rail-tenant-owner@example.com", tenantx, tenantDB)
	ownerRail := partial2.NewNavigationRail(ownerCtx, harness.infra, partial2.SpacesNavigationRailValue(tenantID), nil)
	// the collapsed rail has no selector, thus it leads to Account as well
	assertNavigationRailLabels(t, ownerRail.CollapsedItems(), "Organization", "Account", "Usage", "Users", "Settings")
	assertNavigationRailLabels(t, ownerRail.ExpandedItems(), "Usage", "Users", "Settings")
	assertNavigationRailLabels(t, ownerRail.CompactNavigationItems(), "Organization", "Usage", "Users", "Settings")
	assertNavigationRailItemActive(t, ownerRail.CollapsedItems(), "Organization")
	if !requireSectionSelector(t, ownerRail, "Organization").IsActive {
		t.Fatal("expected the organization selector to stand for the active organization page")
	}

	usersRail := partial2.NewNavigationRail(ownerCtx, harness.infra, partial2.TenantUsersNavigationRailValue(tenantID), nil)
	assertNavigationRailItemActive(t, usersRail.ExpandedItems(), "Users")
	if requireSectionSelector(t, usersRail, "Organization").IsActive {
		t.Fatal("expected the organization selector to be inactive on Users")
	}
	settingsRail := partial2.NewNavigationRail(ownerCtx, harness.infra, partial2.TenantSettingsNavigationRailValue(tenantID), nil)
	assertNavigationRailItemActive(t, settingsRail.ExpandedItems(), "Settings")
	ownerRollback()

	createAccount(t, harness.mainDB, "rail-tenant-user@example.com", "supersecret")
	nonOwnerAccount := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText("rail-tenant-user@example.com"))).
		OnlyX(context.Background())
	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(tenantx.ID).
		SetAccountID(nonOwnerAccount.ID).
		SetRole(tenantrole.User).
		SaveX(context.Background())
	tenantDB.ReadWriteConn.User.Create().
		SetAccountID(nonOwnerAccount.ID).
		SetRole(tenantrole.User).
		SetEmail("rail-tenant-user@example.com").
		SetFirstName("Test").
		SetLastName("User").
		SaveX(context.Background())

	nonOwnerCtx, nonOwnerRollback := newNavigationRailTenantContext(t, harness, "rail-tenant-user@example.com", tenantx, tenantDB)
	defer nonOwnerRollback()
	nonOwnerRail := partial2.NewNavigationRail(nonOwnerCtx, harness.infra, partial2.SpacesNavigationRailValue(tenantID), nil)
	// Usage is open to all members, see OrganizationUsagePage.
	assertNavigationRailLabels(t, nonOwnerRail.CollapsedItems(), "Organization", "Account", "Usage")
	assertNavigationRailLabels(t, nonOwnerRail.ExpandedItems(), "Usage")
	assertNavigationRailLabels(t, nonOwnerRail.CompactNavigationItems(), "Organization", "Usage")
}

func TestNavigationRailShowsSpaceDestinations(t *testing.T) {
	harness := newActionTestHarness(t)

	ownerAccount, tenantx := signUpAccount(t, harness, "rail-space-owner@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)

	mainTx, tenantTx, tenantCtx := newTenantContext(t, harness, ownerAccount, tenantx, tenantDB)
	createSpaceViaCmd(t, harness.actions, tenantCtx, "Archive")
	createSpaceViaCmd(t, harness.actions, tenantCtx, "Docs")
	createSpaceViaCmd(t, harness.actions, tenantCtx, "Projects")
	if err := mainTx.Commit(); err != nil {
		_ = tenantTx.Rollback()
		t.Fatalf("commit main tx: %v", err)
	}
	if err := tenantTx.Commit(); err != nil {
		t.Fatalf("commit tenant tx: %v", err)
	}

	tenantCtx, rollback := newNavigationRailTenantContext(t, harness, "rail-space-owner@example.com", tenantx, tenantDB)
	defer rollback()

	spacex := tenantCtx.TTx.Space.Query().Where(space.Name("Docs")).OnlyX(tenantCtx)
	spaceCtx := ctxx.NewSpaceContext(tenantCtx, spacex)
	rail := partial2.NewNavigationRail(spaceCtx, harness.infra, "tags", nil)

	assertNavigationRailLabels(t, rail.GetItems(),
		"Files", "Inbox", "Trash", "Manage Space", "Document types", "Tags", "Fields", "Users")
	assertNavigationRailLabels(t, rail.ExpandedItems(),
		"Files", "Inbox", "Trash", "Manage Space", "Document types", "Tags", "Fields", "Users")
	assertNavigationRailLabels(t, rail.TopItems)
	assertNavigationRailLabels(t, rail.CollapsedItems(),
		"Files", "Inbox", "Trash", "Document types", "Tags", "Fields", "Users")

	selector := requireSectionSelector(t, rail, "Docs")
	if selector.IsActive {
		t.Fatal("expected the Space selector never to be active; Files stands for the Space")
	}
	if selector.NavigationAttrs.HxGet != "" {
		t.Fatalf("expected the Space selector to open only its menu, got %q", selector.NavigationAttrs.HxGet)
	}
	// the whole selector opens the menu, there is no link next to the menu button
	rr := httptest.NewRecorder()
	if err := harness.infra.Renderer().Render(httpx.NewResponseWriter(rr), spaceCtx, selector); err != nil {
		t.Fatalf("render selector: %v", err)
	}
	if html := rr.Body.String(); !strings.Contains(html, "js-combobox-current") || strings.Contains(html, "<a href=") {
		t.Fatal("expected the Space selector to be a menu button without a link")
	}
	assertSectionSelectorEntries(t, rail, spaceCtx,
		"Organization", "Account", "# Spaces", "Archive", "Docs", "Projects")
	for _, item := range selector.Menu.Items {
		if !item.IsSelected {
			continue
		}
		if label := item.Label.String(spaceCtx); label != "Docs" {
			t.Fatalf("expected only Docs to be selected, got %q", label)
		}
	}

	compactWant := []string{"Files", "Document types", "Tags", "Fields"}
	if got := navigationRailLabels(rail.CompactNavigationItems()); !reflect.DeepEqual(got, compactWant) {
		t.Fatalf("expected compact metadata rail labels %v, got %v", compactWant, got)
	}
	assertNavigationRailItemActive(t, rail.GetItems(), "Tags")
	assertNavigationRailItemActive(t, rail.CompactNavigationItems(), "Tags")

	browseRail := partial2.NewNavigationRail(spaceCtx, harness.infra, "browse", nil)
	compactWant = []string{"Files", "Inbox", "Trash", "Metadata"}
	if got := navigationRailLabels(browseRail.CompactNavigationItems()); !reflect.DeepEqual(got, compactWant) {
		t.Fatalf("expected compact default rail labels %v, got %v", compactWant, got)
	}
	assertNavigationRailItemActive(t, browseRail.CompactNavigationItems(), "Files")
	assertNavigationRailItemActive(t, browseRail.ExpandedItems(), "Files")

	documentTypesRail := partial2.NewNavigationRail(spaceCtx, harness.infra, "document-types", nil)
	assertNavigationRailItemActive(
		t,
		documentTypesRail.CompactNavigationItems(),
		"Document types",
	)
}

func TestNavigationRailShowsOnlySetupEntriesWhenPasskeyEnrollmentRequired(t *testing.T) {
	harness := newActionTestHarness(t)

	email := "tenant-passkey-navigation-rail@example.com"
	createAccount(t, harness.mainDB, email, "supersecret")
	accountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())

	now := time.Now()
	tenantRequired := harness.mainDB.ReadWriteConn.Tenant.Create().
		SetName("Required Tenant").
		SetCountry(country.Unknown).
		SetPlan(plan.Unknown).
		SetTermsOfServiceAccepted(now).
		SetPrivacyPolicyAccepted(now).
		SetPasskeyAuthEnforced(true).
		SaveX(context.Background())

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(tenantRequired.ID).
		SetAccountID(accountx.ID).
		SetRole(tenantrole.Owner).
		SetIsDefault(true).
		SaveX(context.Background())

	_, mainCtx, rollback := newNavigationRailMainContext(t, harness, email)
	defer rollback()

	mainCtx.VisitorCtx().IsSSOSession = true
	ssoRail := partial2.NewNavigationRail(mainCtx, harness.infra, "dashboard", nil)
	assertNavigationRailLabelsContain(t, ssoRail.GetItems(), "Account")

	mainCtx.VisitorCtx().IsSSOSession = false
	rail := partial2.NewNavigationRail(mainCtx, harness.infra, "dashboard", nil)
	got := navigationRailLabels(rail.GetItems())
	want := []string{"Dashboard"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected setup rail labels %v, got %v", want, got)
	}
	if rail.ExpandedSelector != nil {
		t.Fatal("expected no section selector during passkey enrollment")
	}
	got = navigationRailLabels(rail.FooterItems)
	want = []string{"Sign out"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected setup footer labels %v, got %v", want, got)
	}
}

func TestNavigationRailPluginMenuItemsBelongToTheSystemSection(t *testing.T) {
	harness := newActionTestHarness(t)
	harness.infra.PluginRegistry().SetPlugins(navigationRailTestPlugin{})

	createAccountWithRole(t, harness.mainDB, "rail-plugin-admin@example.com", "supersecret", mainrole.Admin)
	_, adminCtx, adminRollback := newNavigationRailMainContext(t, harness, "rail-plugin-admin@example.com")
	defer adminRollback()

	rail := partial2.NewNavigationRail(adminCtx, harness.infra, "menu-plugin", nil)
	requireSectionSelector(t, rail, "System")
	assertNavigationRailLabels(t, rail.TopItems, "Settings", "Menu Plugin")
	assertNavigationRailItemActive(t, rail.TopItems, "Menu Plugin")
	assertNavigationRailItemActive(t, rail.CollapsedItems(), "System")
	wantFooter := []string{"About SimpleDMS", "Footer Plugin", "Sign out"}
	if got := navigationRailLabels(rail.FooterItems); !reflect.DeepEqual(got, wantFooter) {
		t.Fatalf("expected footer labels %v, got %v", wantFooter, got)
	}

	dashboardRail := partial2.NewNavigationRail(adminCtx, harness.infra, "dashboard", nil)
	assertNavigationRailLabelsExcludeRecursive(t, dashboardRail.TopItems, "Menu Plugin")

	createAccount(t, harness.mainDB, "rail-plugin@example.com", "supersecret")
	_, userCtx, userRollback := newNavigationRailMainContext(t, harness, "rail-plugin@example.com")
	defer userRollback()

	userRail := partial2.NewNavigationRail(userCtx, harness.infra, "menu-plugin", nil)
	requireSectionSelector(t, userRail, "Dashboard")
	assertNavigationRailLabels(t, userRail.TopItems)
}

type navigationRailTestPlugin struct{}

func (navigationRailTestPlugin) Name() string {
	return "navigation-rail-test"
}

func (navigationRailTestPlugin) ExtendMenuItems(
	ctx ctxx.Context,
	items []*widget.MenuItem,
) []*widget.MenuItem {
	return append(items, &widget.MenuItem{
		LeadingIcon: "extension",
		Label:       widget.T("Menu Plugin"),
		RadioValue:  "menu-plugin",
		HTMXAttrs: widget.HTMXAttrs{
			HxGet: "/menu-plugin/",
		},
	})
}

func (navigationRailTestPlugin) ExtendNavigationRailFooterItems(
	ctx ctxx.Context,
	items []*widget.NavigationRailItem,
	active string,
) []*widget.NavigationRailItem {
	return append(items, &widget.NavigationRailItem{
		Key:   "footer-plugin",
		Value: "footer-plugin",
		Label: "Footer Plugin",
		Icon:  "extension",
		Href:  "/footer-plugin/",
	})
}

func newNavigationRailMainContext(
	t testing.TB,
	harness *actionTestHarness,
	email string,
) (*entmain.Tx, *ctxx.MainContext, func()) {
	t.Helper()

	mainTx, err := harness.mainDB.ReadOnlyConn.Tx(context.Background())
	if err != nil {
		t.Fatalf("start main tx: %v", err)
	}
	accountx := mainTx.Account.Query().
		Where(account.Email(entx.NewCIText(email))).
		OnlyX(context.Background())

	visitorCtx := ctxx.NewVisitorContext(
		context.Background(),
		mainTx,
		harness.i18n,
		"",
		"",
		true,
		false,
		harness.infra.SystemConfig().CommercialLicenseEnabled(),
	)
	mainCtx := ctxx.NewMainContext(
		visitorCtx,
		accountx,
		harness.i18n,
		harness.mainDB,
		harness.tenantDBs,
		true,
	)

	return mainTx, mainCtx, func() {
		_ = mainTx.Rollback()
	}
}

// newNavigationRailTenantContext loads the tenant within the read-only request transaction,
// as the router does, so that model queries on it do not wait for the database lock.
func newNavigationRailTenantContext(
	t testing.TB,
	harness *actionTestHarness,
	email string,
	tenantx *entmain.Tenant,
	tenantDB *sqlx.TenantDB,
) (*ctxx.TenantContext, func()) {
	t.Helper()

	mainTx, mainCtx, mainRollback := newNavigationRailMainContext(t, harness, email)
	tenantTx, err := tenantDB.ReadOnlyConn.Tx(context.Background())
	if err != nil {
		mainRollback()
		t.Fatalf("start tenant tx: %v", err)
	}
	tenantInTx := mainTx.Tenant.GetX(context.Background(), tenantx.ID)
	return loadTenantContext(t, mainCtx, tenantTx, tenantInTx, true), func() {
		_ = tenantTx.Rollback()
		mainRollback()
	}
}

func navigationRailLabels(items []*widget.NavigationRailItem) []string {
	labels := make([]string, 0, len(items))
	for _, item := range items {
		if item == nil || item.Label == "" {
			continue
		}
		labels = append(labels, item.Label)
	}
	return labels
}

func navigationRailLabelsRecursive(items []*widget.NavigationRailItem) []string {
	labels := make([]string, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		if item.Label != "" {
			labels = append(labels, item.Label)
		}
		labels = append(labels, navigationRailLabelsRecursive(item.Children)...)
	}
	return labels
}

func assertNavigationRailLabelsContain(
	t testing.TB,
	items []*widget.NavigationRailItem,
	wantLabels ...string,
) {
	t.Helper()
	labels := navigationRailLabels(items)
	for _, want := range wantLabels {
		if !navigationRailLabelsContain(labels, want) {
			t.Fatalf("expected rail labels to contain %q, got %v", want, labels)
		}
	}
}

func assertNavigationRailLabelsExcludeRecursive(
	t testing.TB,
	items []*widget.NavigationRailItem,
	wantExcludedLabels ...string,
) {
	t.Helper()
	labels := navigationRailLabelsRecursive(items)
	for _, excluded := range wantExcludedLabels {
		if navigationRailLabelsContain(labels, excluded) {
			t.Fatalf("expected rail labels to exclude %q, got %v", excluded, labels)
		}
	}
}

func assertNavigationRailItemActive(
	t testing.TB,
	items []*widget.NavigationRailItem,
	activeLabel string,
) {
	t.Helper()
	for _, item := range items {
		if item == nil || item.Label != activeLabel {
			continue
		}
		if !item.IsActive {
			t.Fatalf("expected rail item %q to be active", activeLabel)
		}
		return
	}
	t.Fatalf(
		"expected rail labels to contain active item %q, got %v",
		activeLabel,
		navigationRailLabels(items),
	)
}

func navigationRailLabelsContain(labels []string, want string) bool {
	for _, label := range labels {
		if label == want {
			return true
		}
	}
	return false
}

func assertNavigationRailLabels(t testing.TB, items []*widget.NavigationRailItem, want ...string) {
	t.Helper()
	got := navigationRailLabels(items)
	if len(want) == 0 && len(got) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected rail labels %v, got %v", want, got)
	}
}

func requireSectionSelector(t testing.TB, rail *widget.NavigationRail, label string) *widget.Combobox {
	t.Helper()
	selector, ok := rail.ExpandedSelector.(*widget.Combobox)
	if !ok || selector == nil {
		t.Fatalf("expected a section selector, got %#v", rail.ExpandedSelector)
	}
	if selector.Input.Placeholder != label {
		t.Fatalf("expected section selector %q, got %q", label, selector.Input.Placeholder)
	}
	if selector.NavigationAttrs == nil {
		t.Fatalf("expected section selector %q to be a navigation selector", label)
	}
	return selector
}

func assertSectionSelectorOptions(
	t testing.TB,
	rail *widget.NavigationRail,
	ctx ctxx.Context,
	want ...string,
) {
	t.Helper()
	selector, ok := rail.ExpandedSelector.(*widget.Combobox)
	if !ok || selector == nil {
		t.Fatalf("expected a section selector, got %#v", rail.ExpandedSelector)
	}
	var got []string
	for _, item := range selector.Menu.Items {
		if item.IsSubheader {
			continue
		}
		got = append(got, item.Label.String(ctx))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected section selector options %v, got %v", want, got)
	}
}

// assertSectionSelectorEntries also lists the labels, prefixed with "# ".
func requireSectionMenuItem(
	t testing.TB,
	rail *widget.NavigationRail,
	ctx ctxx.Context,
	label string,
) *widget.MenuItem {
	t.Helper()
	selector, ok := rail.ExpandedSelector.(*widget.Combobox)
	if !ok || selector == nil {
		t.Fatalf("expected a section selector, got %#v", rail.ExpandedSelector)
	}
	for _, item := range selector.Menu.Items {
		if !item.IsSubheader && item.Label.String(ctx) == label {
			return item
		}
	}
	t.Fatalf("expected section selector entry %q", label)
	return nil
}

func assertSectionSelectorEntries(
	t testing.TB,
	rail *widget.NavigationRail,
	ctx ctxx.Context,
	want ...string,
) {
	t.Helper()
	selector, ok := rail.ExpandedSelector.(*widget.Combobox)
	if !ok || selector == nil {
		t.Fatalf("expected a section selector, got %#v", rail.ExpandedSelector)
	}
	var got []string
	for _, item := range selector.Menu.Items {
		label := item.Label.String(ctx)
		if item.IsSubheader {
			label = "# " + label
		}
		got = append(got, label)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected section selector entries %v, got %v", want, got)
	}
}
