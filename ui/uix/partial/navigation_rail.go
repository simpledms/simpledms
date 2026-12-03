package partial

import (
	"log"
	"sort"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	maintenant "github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/systemstatus"
	tenantmodel "github.com/simpledms/simpledms/model/main/tenant"
	"github.com/simpledms/simpledms/model/main/tenantaccess"
	"github.com/simpledms/simpledms/ui/uix/event"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
)

// fab must be injected because it differs on each page...
func NewNavigationRail(
	ctx ctxx.Context,
	infra *common.Infra,
	active string,
	fabs []*widget.FloatingActionButton,
) *widget.NavigationRail {
	rail := &widget.NavigationRail{
		// must be after main block, otherwise margin is added on top
		// and z-index: 1 is necessary on fab
		FABs: fabs,
		HTMXAttrs: widget.HTMXAttrs{
			HxGet:     ".",
			HxPushURL: "false",
			HxTarget:  "#" + widget.NavigationRailID,
			HxSelect:  "#" + widget.NavigationRailID,
			HxSwap:    "outerHTML",
			HxTrigger: event.HxTrigger(event.SpaceCreated, event.SpaceUpdated, event.SpaceDeleted,
				event.AccountUpdated, event.UserAssignedToSpace, event.UserUnassignedFromSpace),
			// Requery the actual page so its context, active destination and FABs survive.
			HxOn: &widget.HxOn{
				Event: "htmx:config-request",
				Handler: "if (event.detail.elt === this) { " +
					"event.detail.path = window.location.pathname + window.location.search; }",
			},
		},
	}

	if isTenantPasskeyEnrollmentRequired(ctx) {
		rail.Items = tenantPasskeyEnrollmentNavigationRailItems(ctx)
		rail.FooterItems = append(rail.FooterItems, signOutNavigationRailItem(ctx))
		rail.SetActiveValue(active)
		return rail
	}

	rail.FooterItems = footerNavigationRailItems(ctx, infra, active)
	if !ctx.IsMainCtx() {
		rail.Items = []*widget.NavigationRailItem{signInNavigationRailItem(ctx)}
		rail.SetActiveValue(active)
		return rail
	}

	pluginItems := systemPluginNavigationRailItems(ctx, infra)
	section := navigationRailSectionOf(ctx, active, pluginItems)
	defaultTenant := defaultNavigationRailTenant(ctx)
	selector := sectionCombobox(ctx, infra, section, defaultTenant)
	rail.ExpandedSelector = selector
	switch section {
	case spaceNavigationRailSection:
		rail.Items = spaceNavigationRailItems(ctx)
		rail.CompactItems = spaceCompactNavigationRailItems(ctx, active)
	case organizationNavigationRailSection:
		rail.CompactItems = organizationNavigationRailItems(ctx, infra)
		rail.Items = withSectionChoiceNavigationRailItems(ctx, infra, rail.CompactItems, section, active)
	case accountNavigationRailSection:
		rail.Items = accountNavigationRailItems(ctx, infra, defaultTenant, active)
	case systemNavigationRailSection:
		rail.Items = sectionChoiceNavigationRailItems(ctx, infra, defaultTenant, section, active)
		rail.TopItems = append(
			[]*widget.NavigationRailItem{systemSettingsNavigationRailItem(ctx)},
			pluginItems...,
		)
		// the selector stands for the status page, thus it carries the badge of the collapsed
		// rail's System item
		selector.BadgeLabel, selector.HasSmallBadge = systemStatusBadgeLabel(ctx, infra)
	default:
		rail.Items = sectionChoiceNavigationRailItems(ctx, infra, defaultTenant, section, active)
	}
	rail.SetActiveValue(active)

	return rail
}

// navigationRailSection is the part of the app the rail shows destinations for. The expanded
// rail's selector switches between them; the collapsed rail offers the default organization
// (or the Dashboard), Account, and System as destinations because it has no selector.
type navigationRailSection int

const (
	dashboardNavigationRailSection navigationRailSection = iota
	accountNavigationRailSection
	systemNavigationRailSection
	organizationNavigationRailSection
	spaceNavigationRailSection
)

// navigationRailSectionOf assigns pages outside a section, such as About or legal pages,
// to the Dashboard section. Only accounts without an initialized organization see the
// Dashboard page itself, see DashboardPage.
func navigationRailSectionOf(
	ctx ctxx.Context,
	active string,
	systemPluginItems []*widget.NavigationRailItem,
) navigationRailSection {
	if ctx.IsSpaceCtx() {
		return spaceNavigationRailSection
	}
	if ctx.IsTenantCtx() {
		return organizationNavigationRailSection
	}
	switch active {
	case "account", "webdav-credentials", "mcp-credentials":
		return accountNavigationRailSection
	case "system", "system-settings":
		return systemNavigationRailSection
	}
	for _, item := range systemPluginItems {
		if item.Value == active {
			return systemNavigationRailSection
		}
	}
	return dashboardNavigationRailSection
}

func NewNavigationRailToggle() *widget.NavigationRailToggle {
	return &widget.NavigationRailToggle{}
}

// SpacesNavigationRailValue returns the active value for a tenant Spaces overview item.
func SpacesNavigationRailValue(tenantID string) string {
	return "spaces-" + tenantID
}

// TenantUsersNavigationRailValue returns the active value for a tenant Users item.
func TenantUsersNavigationRailValue(tenantID string) string {
	return "tenant-users-" + tenantID
}

// TenantUsageNavigationRailValue returns the active value for a tenant Usage item.
func TenantUsageNavigationRailValue(tenantID string) string {
	return "tenant-usage-" + tenantID
}

// IsOrganizationUsageAvailable reports whether organizations have a Usage page. The storage
// quota it shows is enforced in SaaS mode only.
func IsOrganizationUsageAvailable(infra *common.Infra) bool {
	return infra.SystemConfig().IsSaaSModeEnabled()
}

// TenantSettingsNavigationRailValue returns the active value for a tenant Settings item.
func TenantSettingsNavigationRailValue(tenantID string) string {
	return "tenant-settings-" + tenantID
}

func footerNavigationRailItems(
	ctx ctxx.Context,
	infra *common.Infra,
	active string,
) []*widget.NavigationRailItem {
	var items []*widget.NavigationRailItem

	if !ctx.VisitorCtx().CommercialLicenseEnabled {
		items = append(items, aboutNavigationRailItem(ctx))
	}

	items = infra.PluginRegistry().ExtendNavigationRailFooterItems(
		ctx,
		items,
		active,
	)
	if ctx.IsMainCtx() {
		items = append(items, signOutNavigationRailItem(ctx))
	}
	return items
}

func spaceNavigationRailItems(ctx ctxx.Context) []*widget.NavigationRailItem {
	tenantID := ctx.SpaceCtx().TenantID
	spaceID := ctx.SpaceCtx().SpaceID

	return []*widget.NavigationRailItem{
		pageNavigationRailItem(
			"browse",
			widget.T("Files").String(ctx),
			"folder_open",
			route2.BrowseRoot(tenantID, spaceID),
		),
		pageNavigationRailItem(
			"inbox",
			widget.T("Inbox").String(ctx),
			"inbox",
			route2.InboxRoot(tenantID, spaceID),
		),
		pageNavigationRailItem(
			"trash",
			widget.T("Trash").String(ctx),
			"delete",
			route2.TrashRoot(tenantID, spaceID),
		),
		widget.NewNavigationRailLabel("manage", widget.T("Manage Space").String(ctx)),
		pageNavigationRailItem(
			"document-types",
			widget.T("Document types").String(ctx),
			"category",
			route2.ManageDocumentTypes(tenantID, spaceID),
		),
		pageNavigationRailItem(
			"tags",
			widget.T("Tags").String(ctx),
			"label",
			route2.ManageTags(tenantID, spaceID),
		),
		pageNavigationRailItem(
			"fields",
			widget.T("Fields").String(ctx),
			"tune",
			route2.ManageProperties(tenantID, spaceID),
		),
		pageNavigationRailItem(
			"manage-users",
			widget.T("Users").String(ctx),
			"person",
			route2.ManageUsersOfSpace(tenantID, spaceID),
		),
	}
}

func spaceCompactNavigationRailItems(ctx ctxx.Context, active string) []*widget.NavigationRailItem {
	tenantID := ctx.SpaceCtx().TenantID
	spaceID := ctx.SpaceCtx().SpaceID

	if isMetadataNavigationRailActive(active) {
		return []*widget.NavigationRailItem{
			pageNavigationRailItem(
				"browse",
				widget.T("Files").String(ctx),
				"folder_open",
				route2.BrowseRoot(tenantID, spaceID),
			),
			pageNavigationRailItem(
				"document-types",
				widget.T("Document types").String(ctx),
				"category",
				route2.ManageDocumentTypes(tenantID, spaceID),
			),
			pageNavigationRailItem(
				"tags",
				widget.T("Tags").String(ctx),
				"label",
				route2.ManageTags(tenantID, spaceID),
			),
			pageNavigationRailItem(
				"fields",
				widget.T("Fields").String(ctx),
				"tune",
				route2.ManageProperties(tenantID, spaceID),
			),
		}
	}

	return []*widget.NavigationRailItem{
		pageNavigationRailItem(
			"browse",
			widget.T("Files").String(ctx),
			"folder_open",
			route2.BrowseRoot(tenantID, spaceID),
		),
		pageNavigationRailItem(
			"inbox",
			widget.T("Inbox").String(ctx),
			"inbox",
			route2.InboxRoot(tenantID, spaceID),
		),
		pageNavigationRailItem(
			"trash",
			widget.T("Trash").String(ctx),
			"delete",
			route2.TrashRoot(tenantID, spaceID),
		),
		pageNavigationRailItem(
			"metadata",
			widget.T("Metadata").String(ctx),
			"database",
			route2.ManageDocumentTypes(tenantID, spaceID),
		),
	}
}

func isMetadataNavigationRailActive(active string) bool {
	return active == "document-types" || active == "tags" || active == "fields"
}

func tenantPasskeyEnrollmentNavigationRailItems(ctx ctxx.Context) []*widget.NavigationRailItem {
	return []*widget.NavigationRailItem{dashboardNavigationRailItem(ctx)}
}

// sectionChoiceNavigationRailItems lists the default organization, or the Dashboard without
// one, Account, and System for the collapsed rail; the expanded rail offers them in its
// selector instead.
func sectionChoiceNavigationRailItems(
	ctx ctxx.Context,
	infra *common.Infra,
	defaultTenant *entmain.Tenant,
	section navigationRailSection,
	active string,
) []*widget.NavigationRailItem {
	home := dashboardNavigationRailItem(ctx)
	if defaultTenant != nil {
		home = organizationNavigationRailItem(ctx, defaultTenant.PublicID.String())
	}
	items := []*widget.NavigationRailItem{
		home,
		accountNavigationRailItem(ctx),
	}
	if ctx.MainCtx().Account.Role == mainrole.Admin {
		items = append(items, systemNavigationRailItem(ctx, infra, section, active))
	}
	for _, item := range items {
		item.IsCollapsedOnly = true
	}
	return items
}

func accountNavigationRailItems(
	ctx ctxx.Context,
	infra *common.Infra,
	defaultTenant *entmain.Tenant,
	active string,
) []*widget.NavigationRailItem {
	choices := sectionChoiceNavigationRailItems(ctx, infra, defaultTenant, accountNavigationRailSection, active)
	items := append([]*widget.NavigationRailItem{}, choices[:2]...)
	items = append(items, webDAVCredentialsNavigationRailItem(ctx))
	// MCP credentials require a full Session, see CreateMCPCredentialCmd.
	if !ctx.VisitorCtx().IsTemporarySession {
		items = append(items, mcpCredentialsNavigationRailItem(ctx))
	}
	return append(items, choices[2:]...)
}

// organizationNavigationRailItems lists the pages of the current organization. Its own page
// (Organization) is the one the expanded rail's selector stands for. Usage is open to all
// members, Users and Settings to owners only.
func organizationNavigationRailItems(ctx ctxx.Context, infra *common.Infra) []*widget.NavigationRailItem {
	tenantID := ctx.TenantCtx().TenantID
	organization := organizationNavigationRailItem(ctx, tenantID)
	organization.IsCollapsedOnly = true
	items := []*widget.NavigationRailItem{organization}
	if IsOrganizationUsageAvailable(infra) {
		items = append(items, pageNavigationRailItem(
			TenantUsageNavigationRailValue(tenantID),
			widget.T("Usage").String(ctx),
			"data_usage",
			route2.OrganizationUsage(tenantID),
		))
	}
	// the same check as the pages, see RequireTenantOwner
	if ctx.TenantCtx().User.Role == tenantrole.Owner {
		items = append(
			items,
			pageNavigationRailItem(
				TenantUsersNavigationRailValue(tenantID),
				widget.T("Users").String(ctx),
				"person",
				route2.ManageUsersOfTenant(tenantID),
			),
			pageNavigationRailItem(
				TenantSettingsNavigationRailValue(tenantID),
				widget.T("Settings").String(ctx),
				"settings",
				route2.OrganizationSettings(tenantID),
			),
		)
	}
	return items
}

// withSectionChoiceNavigationRailItems adds Account and, for administrators, System to the
// organization's destinations, as in Erdikon. They are for the collapsed rail, which has no
// selector; the bottom bar keeps the organization's destinations.
func withSectionChoiceNavigationRailItems(
	ctx ctxx.Context,
	infra *common.Infra,
	organizationItems []*widget.NavigationRailItem,
	section navigationRailSection,
	active string,
) []*widget.NavigationRailItem {
	account := accountNavigationRailItem(ctx)
	account.IsCollapsedOnly = true
	items := append([]*widget.NavigationRailItem{organizationItems[0], account}, organizationItems[1:]...)
	if ctx.MainCtx().Account.Role == mainrole.Admin {
		system := systemNavigationRailItem(ctx, infra, section, active)
		system.IsCollapsedOnly = true
		items = append(items, system)
	}
	return items
}

func organizationNavigationRailItem(ctx ctxx.Context, tenantID string) *widget.NavigationRailItem {
	return pageNavigationRailItem(
		SpacesNavigationRailValue(tenantID),
		widget.T("Organization").String(ctx),
		"business",
		route2.SpacesRoot(tenantID),
	)
}

// defaultNavigationRailTenant returns the organization DashboardPage leads to, or nil.
func defaultNavigationRailTenant(ctx ctxx.Context) *entmain.Tenant {
	mainCtx := ctx.MainCtx()
	tenantx, ok, err := tenantaccess.NewTenantAccessService().DefaultInitializedTenant(
		ctx, mainCtx.MainTx, mainCtx.Account.ID,
	)
	if err != nil {
		log.Println(err)
		return nil
	}
	if !ok {
		return nil
	}
	return tenantx
}

// sectionCombobox shows the current section and switches to another one. Like in Erdikon, a
// single organization leads with its own page, followed by Account, System, and its Spaces
// under a label. Several organizations follow these sections, each one's page and Spaces
// under its name. Only accounts without an organization page have the Dashboard. The label
// opens the section's own page.
func sectionCombobox(
	ctx ctxx.Context,
	infra *common.Infra,
	section navigationRailSection,
	defaultTenant *entmain.Tenant,
) *widget.Combobox {
	spacesByTenant, err := ctx.MainCtx().ReadOnlyAccountSpacesByTenant(ctx)
	if err != nil {
		log.Println(err)
		spacesByTenant = nil
	}

	spacesByTenantID := make(map[int64][]*enttenant.Space, len(spacesByTenant))
	for tenantx, spaces := range spacesByTenant {
		spacesByTenantID[tenantx.ID] = spaces
	}
	var organizations []organizationMenuGroup
	for _, tenantx := range navigationRailTenants(ctx) {
		if group, ok := organizationMenuItems(ctx, section, tenantx, spacesByTenantID[tenantx.ID]); ok {
			organizations = append(organizations, group)
		}
	}
	var sections []*widget.MenuItem
	if defaultTenant == nil {
		sections = append(sections, sectionMenuItem("dashboard", "Dashboard", route2.Dashboard(),
			section == dashboardNavigationRailSection))
	}
	sections = append(sections, sectionMenuItem("account_circle", "Account", route2.Account(),
		section == accountNavigationRailSection))
	if ctx.MainCtx().Account.Role == mainrole.Admin {
		system := sectionMenuItem("settings", "System", route2.System(),
			section == systemNavigationRailSection)
		// the entry opens the status page, thus it carries the badge in every section
		system.BadgeLabel, system.HasSmallBadge = systemStatusBadgeLabel(ctx, infra)
		sections = append(sections, system)
	}

	var items []*widget.MenuItem
	if len(organizations) == 1 {
		organization := organizations[0]
		if organization.page != nil {
			items = append(items, organization.page)
		}
		items = append(items, sections...)
		if len(organization.spaces) > 0 {
			items = append(items, &widget.MenuItem{Label: widget.T("Spaces"), IsSubheader: true})
			items = append(items, organization.spaces...)
		}
	} else {
		items = sections
		for _, organization := range organizations {
			items = append(items, &widget.MenuItem{Label: widget.Tu(organization.name), IsSubheader: true})
			if organization.page != nil {
				items = append(items, organization.page)
			}
			items = append(items, organization.spaces...)
		}
	}

	combobox := &widget.Combobox{
		Input: &widget.Input{ //nolint:staticcheck // Combobox requires this legacy input type.
			Label:        widget.T("Select Space"),
			TrailingIcon: widget.NewIcon("expand_more"),
		},
		Menu: &widget.Menu{
			Items:         items,
			EmptyLabel:    widget.T("No matches found."),
			IsAutoPopover: true,
		},
	}
	setSectionComboboxSelection(ctx, combobox, section, defaultTenant)
	return combobox
}

func setSectionComboboxSelection(
	ctx ctxx.Context,
	combobox *widget.Combobox,
	section navigationRailSection,
	defaultTenant *entmain.Tenant,
) {
	label, icon, value, href := widget.T("Dashboard").String(ctx), "dashboard", "dashboard", route2.Dashboard()
	switch section {
	case dashboardNavigationRailSection:
		// pages outside a section, such as About, lead to the default organization
		if defaultTenant != nil {
			tenantID := defaultTenant.PublicID.String()
			label, icon, value, href = widget.T("Organization").String(ctx), "business",
				SpacesNavigationRailValue(tenantID), route2.SpacesRoot(tenantID)
		}
	case accountNavigationRailSection:
		label, icon, value, href = widget.T("Account").String(ctx), "account_circle", "account", route2.Account()
	case systemNavigationRailSection:
		label, icon, value, href = widget.T("System").String(ctx), "settings", "system", route2.System()
	case organizationNavigationRailSection:
		tenantID := ctx.TenantCtx().TenantID
		label, icon, value, href = widget.T("Organization").String(ctx), "business",
			SpacesNavigationRailValue(tenantID), route2.SpacesRoot(tenantID)
	case spaceNavigationRailSection:
		// Files is a destination of its own, thus the Space has no page the selector could
		// stand for and the whole selector opens the menu.
		label, icon, value, href = ctx.SpaceCtx().Space.Name, "workspaces", "", ""
	}
	combobox.Input.Placeholder = label
	combobox.Input.LeadingIcon = widget.NewIcon(icon)
	combobox.Value = value
	combobox.NavigationAttrs = &widget.HTMXAttrs{HxGet: href}
}

// navigationRailTenants lists the organizations the account can enter, also those whose
// Spaces cannot be listed because their database is not open.
func navigationRailTenants(ctx ctxx.Context) []*entmain.Tenant {
	mainCtx := ctx.MainCtx()
	tenants, err := mainCtx.MainTx.Account.QueryTenants(mainCtx.Account).
		Order(maintenant.ByName()).
		All(ctx)
	if err != nil {
		log.Println(err)
		return nil
	}

	accessService := tenantaccess.NewTenantAccessService()
	accessible := make([]*entmain.Tenant, 0, len(tenants))
	for _, tenantx := range tenants {
		// QueryTenants ignores expiry and deletion, see ReadOnlyAccountSpacesByTenant
		hasAccess, err := accessService.HasActiveTenantAssignmentForTenant(
			ctx, mainCtx.MainTx, mainCtx.Account.ID, tenantx.ID,
		)
		if err != nil {
			log.Println(err)
			continue
		}
		if hasAccess {
			accessible = append(accessible, tenantx)
		}
	}
	return accessible
}

// organizationMenuGroup holds an organization's own page, if initialized, and its Spaces.
type organizationMenuGroup struct {
	name   string
	page   *widget.MenuItem
	spaces []*widget.MenuItem
}

// organizationMenuItems reports false for an organization with neither a page nor Spaces.
func organizationMenuItems(
	ctx ctxx.Context,
	section navigationRailSection,
	tenantx *entmain.Tenant,
	spaces []*enttenant.Space,
) (organizationMenuGroup, bool) {
	tenantID := tenantx.PublicID.String()
	isInitialized := tenantmodel.NewTenant(tenantx).IsInitialized()
	if !isInitialized && len(spaces) == 0 {
		return organizationMenuGroup{}, false
	}

	group := organizationMenuGroup{name: tenantx.Name}
	if isInitialized {
		group.page = &widget.MenuItem{
			LeadingIcon: "business",
			Label:       widget.T("Organization"),
			IsSelected: section == organizationNavigationRailSection &&
				ctx.TenantCtx().TenantID == tenantID,
			HTMXAttrs: widget.HTMXAttrs{HxGet: route2.SpacesRoot(tenantID)},
		}
	}
	sort.Slice(spaces, func(i, j int) bool { return spaces[i].Name < spaces[j].Name })
	for _, spacex := range spaces {
		spaceID := spacex.PublicID.String()
		group.spaces = append(group.spaces, &widget.MenuItem{
			LeadingIcon: "workspaces",
			Label:       widget.Tu(spacex.Name),
			IsSelected:  section == spaceNavigationRailSection && ctx.SpaceCtx().SpaceID == spaceID,
			HTMXAttrs:   widget.HTMXAttrs{HxGet: route2.BrowseRoot(tenantID, spaceID)},
		})
	}
	return group, true
}

func sectionMenuItem(
	icon string,
	label string,
	href string,
	isSelected bool,
) *widget.MenuItem {
	return &widget.MenuItem{
		LeadingIcon: icon,
		Label:       widget.T(label),
		IsSelected:  isSelected,
		HTMXAttrs:   widget.HTMXAttrs{HxGet: href},
	}
}

// systemPluginNavigationRailItems projects the plugin menu items into the System section.
// The only implementer contributes system administration pages, thus they are shown to
// system administrators only.
func systemPluginNavigationRailItems(
	ctx ctxx.Context,
	infra *common.Infra,
) []*widget.NavigationRailItem {
	if ctx.MainCtx().Account.Role != mainrole.Admin {
		return nil
	}
	return pluginMenuNavigationRailItems(ctx, infra)
}

func pluginMenuNavigationRailItems(
	ctx ctxx.Context,
	infra *common.Infra,
) []*widget.NavigationRailItem {
	var items []*widget.NavigationRailItem
	for _, item := range infra.PluginRegistry().ExtendMenuItems(ctx, nil) {
		if item == nil || item.IsDivider || item.Label == nil || item.DownloadLinkURL != "" {
			continue
		}
		label := item.Label.String(ctx)
		if label == "" {
			continue
		}
		value := "plugin-menu-" + label
		if item.RadioValue != "" {
			value = item.RadioValue
		}
		items = append(items, &widget.NavigationRailItem{
			HTMXAttrs:  item.HTMXAttrs,
			Key:        value,
			Value:      value,
			Label:      label,
			Icon:       item.LeadingIcon,
			IsDisabled: item.IsDisabled,
		})
	}
	return items
}

func dashboardNavigationRailItem(ctx ctxx.Context) *widget.NavigationRailItem {
	return pageNavigationRailItem(
		"dashboard",
		widget.T("Dashboard").String(ctx),
		"dashboard",
		route2.Dashboard(),
	)
}

func accountNavigationRailItem(ctx ctxx.Context) *widget.NavigationRailItem {
	return pageNavigationRailItem(
		"account",
		widget.T("Account").String(ctx),
		"account_circle",
		route2.Account(),
	)
}

func webDAVCredentialsNavigationRailItem(ctx ctxx.Context) *widget.NavigationRailItem {
	return pageNavigationRailItem(
		"webdav-credentials",
		widget.T("WebDAV").String(ctx),
		"vpn_key",
		route2.WebDAVCredentials(),
	)
}

func mcpCredentialsNavigationRailItem(ctx ctxx.Context) *widget.NavigationRailItem {
	return pageNavigationRailItem(
		"mcp-credentials",
		widget.T("MCP").String(ctx),
		"smart_toy",
		route2.MCPCredentials(),
	)
}

// systemNavigationRailItem is the System destination of the collapsed rail, which lists no
// System sub-pages. It stays active on all of them. It opens the status page and carries
// its error badge.
func systemNavigationRailItem(
	ctx ctxx.Context,
	infra *common.Infra,
	section navigationRailSection,
	active string,
) *widget.NavigationRailItem {
	item := pageNavigationRailItem(
		"system",
		widget.T("System").String(ctx),
		"settings",
		route2.System(),
	)
	if section == systemNavigationRailSection {
		item.Value = active
	}
	item.BadgeLabel, item.HasSmallBadge = systemStatusBadgeLabel(ctx, infra)
	return item
}

// systemStatusBadgeLabel names the most severe problem of the latest status check, if any.
// Warnings count as problems like on the status page, which reports both.
func systemStatusBadgeLabel(ctx ctxx.Context, infra *common.Infra) (string, bool) {
	switch infra.SystemStatusLevel() {
	case systemstatus.StatusLevelError:
		return widget.T("Error").String(ctx), true
	case systemstatus.StatusLevelWarning:
		return widget.T("Warning").String(ctx), true
	default:
		return "", false
	}
}

func systemSettingsNavigationRailItem(ctx ctxx.Context) *widget.NavigationRailItem {
	return pageNavigationRailItem(
		"system-settings",
		widget.T("Settings").String(ctx),
		"settings",
		route2.SystemSettings(),
	)
}

func signInNavigationRailItem(ctx ctxx.Context) *widget.NavigationRailItem {
	return pageNavigationRailItem(
		"sign-in",
		widget.T("Sign in [subject]").String(ctx),
		"login",
		"/",
	)
}

func signOutNavigationRailItem(ctx ctxx.Context) *widget.NavigationRailItem {
	return &widget.NavigationRailItem{
		Key:   "sign-out",
		Value: "sign-out",
		Label: widget.T("Sign out").String(ctx),
		Icon:  "logout",
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: route2.SignOutCmd(),
		},
	}
}

func aboutNavigationRailItem(ctx ctxx.Context) *widget.NavigationRailItem {
	return pageNavigationRailItem(
		"about",
		widget.T("About SimpleDMS").String(ctx),
		"info",
		route2.AboutPage(),
	)
}

func pageNavigationRailItem(key string, label string, icon string, href string) *widget.NavigationRailItem {
	return &widget.NavigationRailItem{
		Key:   key,
		Value: key,
		Label: label,
		Icon:  icon,
		HTMXAttrs: widget.HTMXAttrs{
			HxGet: href,
		},
	}
}

func isTenantPasskeyEnrollmentRequired(ctx ctxx.Context) bool {
	if !ctx.IsMainCtx() {
		return false
	}
	if !ctx.VisitorCtx().IsTemporarySession {
		return false
	}

	accountm := account.NewAccount(ctx.MainCtx().Account)
	passkeyPolicy, err := accountm.PasskeyPolicy(ctx)
	if err != nil {
		log.Println(err)
		passkeyPolicy = account.NewPasskeyPolicy(false, false, false)
	}
	return passkeyPolicy.IsTenantPasskeyEnrollmentRequired()
}
