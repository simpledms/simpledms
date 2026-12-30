package dashboard

import (
	"errors"
	"log"
	"net/url"
	"strings"

	"github.com/simpledms/simpledms/action/auth"
	acommon "github.com/simpledms/simpledms/action/common"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	accountmodel "github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/sso"
	tenantmodel "github.com/simpledms/simpledms/model/main/tenant"
	trashmodel "github.com/simpledms/simpledms/model/tenant/trash"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	partial2 "github.com/simpledms/simpledms/ui/uix/partial"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type OrganizationSettingsPage struct {
	acommon.Page
	infra   *common.Infra
	actions *Actions
}

func NewOrganizationSettingsPage(
	infra *common.Infra,
	actions *Actions,
) *OrganizationSettingsPage {
	return &OrganizationSettingsPage{
		infra:   infra,
		actions: actions,
	}
}

func (qq *OrganizationSettingsPage) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	if err := autil.RequireTenantOwner(ctx); err != nil {
		return err
	}
	auth.AddSSONotice(rw, req)
	return qq.Render(rw, req, ctx, qq.infra, "Settings", qq.Widget(ctx))
}

func (qq *OrganizationSettingsPage) Widget(ctx ctxx.Context) renderable.Renderable {
	tenantID := ctx.TenantCtx().TenantID

	return &widget.MainLayout{
		Navigation: partial2.NewNavigationRail(
			ctx,
			qq.infra,
			partial2.TenantSettingsNavigationRailValue(tenantID),
			nil,
		),
		Content: &widget.DefaultLayout{
			AppBar: qq.appBar(ctx),
			Content: &widget.Container{
				Widget: widget.Widget[widget.Container]{
					ID: "organizationSettings",
				},
				GapY: true,
				HTMXAttrs: widget.HTMXAttrs{
					HxGet: route2.OrganizationSettings(tenantID),
					HxTrigger: event.HxTrigger(
						event.AccountUpdated,
						event.OrganizationPlanChanged,
						event.OrganizationUpdated,
						event.SSOConnectionChanged,
					),
					HxTarget:  "#organizationSettings",
					HxSelect:  "#organizationSettings",
					HxSwap:    "outerHTML",
					HxPushURL: "false",
				},
				Child: qq.content(ctx),
			},
		},
	}
}

func (qq *OrganizationSettingsPage) appBar(ctx ctxx.Context) *widget.AppBar {
	return &widget.AppBar{
		Leading: &widget.Icon{
			Name: "settings",
		},
		LeadingAltMobile: partial2.NewNavigationRailToggle(),
		Title: &widget.AppBarTitle{
			Text: widget.T("Settings"),
		},
	}
}

func (qq *OrganizationSettingsPage) content(ctx ctxx.Context) widget.IWidget {
	tenantx := ctx.TenantCtx().Tenant
	grids := []*widget.Grid{qq.organizationGrid(ctx)}

	if grid, ok := qq.subscriptionGrid(tenantx); ok {
		grids = append(grids, grid)
	}

	if button, ok := qq.passkeyEnforcementBtn(ctx, tenantx); ok {
		status := widget.T("Optional")
		if tenantx.PasskeyAuthEnforced {
			status = widget.T("Required")
		}
		grids = append(grids, &widget.Grid{
			Heading: widget.H(widget.HeadingTypeTitleMd, widget.T("Passkeys")),
			Children: []*widget.Card{{
				Style:    widget.CardStyleFilled,
				Subhead:  widget.T("Sign in with a passkey"),
				Headline: widget.H(widget.HeadingTypeTitleLg, status),
				Actions:  []*widget.Button{button},
			}},
		})
	}
	grids = append(grids, qq.trashGrid(ctx, tenantx))

	if grid, ok := qq.ssoGrid(ctx); ok {
		grids = append(grids, grid)
	}

	var actions []widget.IWidget
	if button, ok := qq.downloadTenantBackupLink(ctx, tenantx); ok {
		actions = append(actions, button)
	}
	if button, ok := qq.deleteTenantBtn(ctx, tenantx); ok {
		actions = append(actions, button)
	}
	if len(actions) > 0 {
		grids = append(grids, &widget.Grid{
			Heading: widget.H(widget.HeadingTypeTitleMd, widget.T("Backup and deletion")),
			Actions: &widget.Row{
				Wrap:     true,
				Children: actions,
			},
		})
	}

	return grids
}

func (qq *OrganizationSettingsPage) organizationGrid(ctx ctxx.Context) *widget.Grid {
	tenantx := ctx.TenantCtx().Tenant
	countryName := widget.T("Not set")
	if tenantx.Country != country.Unknown {
		countryName = widget.T(widget.LabelFromIdentifier(tenantx.Country.String()))
	}
	return &widget.Grid{
		Heading: widget.H(widget.HeadingTypeTitleMd, widget.T("Organization")),
		Children: []*widget.Card{{
			Style:    widget.CardStyleFilled,
			Subhead:  widget.T("Name"),
			Headline: widget.H(widget.HeadingTypeTitleLg, widget.Tu(tenantx.Name)),
			Actions: []*widget.Button{{
				Label:     widget.T("Rename"),
				StyleType: widget.ButtonStyleTypeOutlined,
				HTMXAttrs: qq.actions.RenameOrganizationCmd.ModalLinkAttrs(
					qq.actions.RenameOrganizationCmd.Data(tenantx.Name), "",
				),
			}},
		}, {
			Style:    widget.CardStyleFilled,
			Subhead:  widget.T("Country"),
			Headline: widget.H(widget.HeadingTypeTitleLg, countryName),
			Actions: []*widget.Button{{
				Label:     widget.T("Change country"),
				StyleType: widget.ButtonStyleTypeOutlined,
				HTMXAttrs: widget.HTMXAttrs{
					HxPost: qq.actions.SetCountryCmd.FormEndpointWithParams(
						actionx.ResponseWrapperDialog, "",
					),
					LoadInPopover: true,
				},
			}},
		}, {
			Style:    widget.CardStyleFilled,
			Subhead:  widget.T("Time zone"),
			Headline: widget.H(widget.HeadingTypeTitleLg, widget.Tu(ctx.Location().String())),
			Actions: []*widget.Button{{
				Label:     widget.T("Change time zone"),
				StyleType: widget.ButtonStyleTypeOutlined,
				HTMXAttrs: widget.HTMXAttrs{
					HxPost: qq.actions.SetTimeZoneCmd.FormEndpointWithParams(
						actionx.ResponseWrapperDialog, "",
					),
					LoadInPopover: true,
				},
			}},
		}},
	}
}

// trashGrid lets the owner decide whether users can permanently delete files.
func (qq *OrganizationSettingsPage) trashGrid(ctx ctxx.Context, tenantx *entmain.Tenant) *widget.Grid {
	isAllowed := trashmodel.IsPermanentDeletionAllowed(tenantx)
	card := &widget.Card{
		Style:    widget.CardStyleFilled,
		Subhead:  widget.T("Permanent deletion"),
		Headline: widget.H(widget.HeadingTypeTitleLg, widget.T("Allowed")),
		SupportingText: widget.T(
			"Users can permanently delete files that are in the Trash of their Spaces.",
		),
	}
	attrs := widget.HTMXAttrs{
		HxPost: qq.actions.SetPermanentDeletionCmd.Endpoint(),
		HxVals: util.JSON(qq.actions.SetPermanentDeletionCmd.Data(!isAllowed)),
		HxSwap: "none",
	}
	buttonLabel := widget.T("Disable permanent deletion")
	if !isAllowed {
		card.Headline = widget.H(widget.HeadingTypeTitleLg, widget.T("Not allowed"))
		card.SupportingText = widget.T("Deleted files stay in the Trash and can always be restored.")
		buttonLabel = widget.T("Enable permanent deletion")
		attrs.HxConfirm = widget.T(
			"Enable permanent deletion? All users can then permanently delete files that are in the Trash of their Spaces.",
		).String(ctx)
	}
	card.Actions = []*widget.Button{{
		Label:     buttonLabel,
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: attrs,
	}}
	return &widget.Grid{
		Heading:  widget.H(widget.HeadingTypeTitleMd, widget.T("Trash")),
		Children: []*widget.Card{card},
	}
}

// subscriptionGrid shows the plan, which sets the storage quota in SaaS mode, and lets the
// owner change it.
func (qq *OrganizationSettingsPage) subscriptionGrid(tenantx *entmain.Tenant) (*widget.Grid, bool) {
	if !qq.infra.SystemConfig().IsSaaSModeEnabled() || !tenantmodel.NewTenant(tenantx).IsInitialized() {
		return nil, false
	}

	return &widget.Grid{
		Heading: widget.H(widget.HeadingTypeTitleMd, widget.T("Subscription")),
		Children: []*widget.Card{{
			Style:    widget.CardStyleFilled,
			Headline: widget.H(widget.HeadingTypeTitleLg, widget.T(tenantx.Plan.FormLabel())),
			Subhead:  widget.T("Plan"),
			Actions:  []*widget.Button{qq.changePlanBtn(tenantx)},
		}},
	}, true
}

func (qq *OrganizationSettingsPage) changePlanBtn(tenantx *entmain.Tenant) *widget.Button {
	return &widget.Button{
		Label:     widget.T("Change plan"),
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: qq.actions.ChangeOrganizationPlanDialog.ModalLinkAttrs(tenantx.PublicID.String(), tenantx.Plan),
	}
}

func (qq *OrganizationSettingsPage) passkeyEnforcementBtn(
	ctx ctxx.Context,
	tenantx *entmain.Tenant,
) (*widget.Button, bool) {
	tenantm := tenantmodel.NewTenant(tenantx)
	accountm := accountmodel.NewAccount(ctx.MainCtx().Account)
	if !tenantm.IsOwner(accountm) {
		return nil, false
	}
	if !tenantm.IsInitialized() {
		return nil, false
	}

	buttonLabel := widget.T("Enable passkey enforcement")
	if tenantx.PasskeyAuthEnforced {
		buttonLabel = widget.T("Disable passkey enforcement")
	}

	return &widget.Button{
		Label:     buttonLabel,
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: qq.actions.ToggleTenantPasskeyEnforcementCmd.ModalLinkAttrs(
			qq.actions.ToggleTenantPasskeyEnforcementCmd.Data(
				tenantx.PublicID.String(),
				!tenantx.PasskeyAuthEnforced,
			),
			"",
		),
	}, true
}

// ssoGrid shows the connection to the organization's identity provider. The redirect URI is
// shown before the setup, because the provider asks for it first.
func (qq *OrganizationSettingsPage) ssoGrid(ctx ctxx.Context) (*widget.Grid, bool) {
	tenantCtx := ctx.TenantCtx()
	if !tenantmodel.NewTenant(tenantCtx.Tenant).IsInitialized() {
		return nil, false
	}
	grid := &widget.Grid{
		Heading: widget.H(widget.HeadingTypeTitleMd, widget.T("Single sign-on (SSO)")),
	}
	card := &widget.Card{
		Style:   widget.CardStyleFilled,
		Subhead: widget.T("OpenID Connect"),
	}
	cards := []*widget.Card{card}
	systemConfig := qq.infra.SystemConfig()
	if !sso.PlanAllowsSSO(systemConfig.IsSaaSModeEnabled(), tenantCtx.Tenant.Plan) {
		card.SupportingText = widget.T(auth.SSOPlanText)
		card.Actions = []*widget.Button{qq.changePlanBtn(tenantCtx.Tenant)}
		grid.Children = cards
		return grid, true
	}
	connection, err := sso.NewConnectionService().ByTenantID(ctx, ctx.MainCtx().MainTx, tenantCtx.Tenant.ID)
	if err != nil && !errors.Is(err, sso.ErrNotConfigured) {
		log.Println(err)
		return nil, false
	}
	values := []widget.IWidget{
		credentialValue(ctx, "Redirect URI", systemConfig.AbsoluteURL(route2.SSOCallback(tenantCtx.TenantID))),
	}
	if errors.Is(err, sso.ErrNotConfigured) {
		grid.Children = cards
		card.Headline = widget.H(widget.HeadingTypeTitleLg, widget.T("Not set up"))
		if systemConfig.PublicOrigin() == "" {
			card.SupportingText = publicOriginRequiredText()
			return grid, true
		}
		if !systemConfig.CanConfigureSSO() {
			card.SupportingText = ssoLicenseRequiredText()
			return grid, true
		}
		card.Content = &widget.Column{GapYSize: widget.Gap4, AutoHeight: true, NoOverflowHidden: true, Children: values}
		card.Actions = []*widget.Button{qq.saveSSOConnectionBtn(widget.T("Set up SSO"), "", "")}
		return grid, true
	}

	values = append([]widget.IWidget{credentialValue(ctx, "Issuer", connection.Issuer)}, values...)
	if connection.VerifiedAt != nil {
		values = append(values, credentialValue(
			ctx,
			"Sign-in page",
			systemConfig.AbsoluteURL(route2.OrganizationSignInPage(tenantCtx.TenantID)),
		))
	}
	if !systemConfig.CanConfigureSSO() {
		values = append(values, ssoLicenseRequiredText())
	}
	card.Headline = widget.H(widget.HeadingTypeTitleLg, ssoStatusText(connection))
	card.Content = &widget.Column{GapYSize: widget.Gap4, AutoHeight: true, NoOverflowHidden: true, Children: values}
	card.Actions = []*widget.Button{
		qq.saveSSOConnectionBtn(widget.T("Edit"), connection.Issuer, connection.ClientID),
	}

	if connection.VerifiedAt != nil && !connection.IsRequired {
		card.SupportingText = widget.T(
			"Users can use a password until they sign in with SSO for the first time. Owners can always use one.",
		)
	}

	actions := []widget.IWidget{
		&widget.Button{
			Href: route2.SSOSignIn(tenantCtx.TenantID),
			// The provider's page cannot be loaded by HTMX.
			HTMXAttrs: widget.HTMXAttrs{HxBoost: "false"},
			Label:     widget.T("Test connection"),
			StyleType: widget.ButtonStyleTypeOutlined,
		},
	}
	if connection.IsRequired {
		actions = append(actions, qq.toggleSSORequirementBtn(ctx, true))
	}
	switch {
	case connection.VerifiedAt == nil:
		supportingText := widget.T(
			"Users can sign in with SSO after you have tested the connection successfully.",
		)
		if connection.IsRequired {
			// The provider was changed.
			supportingText = widget.T(
				"SSO is still required. Only owners can sign in until you have tested the connection successfully.",
			)
		}
		cards = append(cards, &widget.Card{
			Style:          widget.CardStyleFilled,
			Headline:       widget.H(widget.HeadingTypeTitleLg, widget.T("Test the connection")),
			SupportingText: supportingText,
		})
	case connection.IsRequired:
	case ctx.MainCtx().Account.PasskeyLoginEnabled:
		actions = append(actions, qq.toggleSSORequirementBtn(ctx, false))
	default:
		cards = append(cards, &widget.Card{
			Style:    widget.CardStyleFilled,
			Headline: widget.H(widget.HeadingTypeTitleLg, widget.T("Require SSO")),
			SupportingText: widget.T(
				"Register a passkey for your account first. You need it to sign in if the identity provider fails.",
			),
			Actions: []*widget.Button{
				qq.actions.DashboardCardsPartial.registerPasskeyBtn(ctx, widget.ButtonStyleTypeOutlined),
			},
		})
	}
	grid.Children = append(cards, qq.ssoUserCreationCard(connection), qq.ssoOffboardingCard(ctx))
	grid.Actions = &widget.Row{
		Wrap:     true,
		Children: append(actions, qq.deleteSSOConnectionBtn(ctx)),
	}
	return grid, true
}

func (qq *OrganizationSettingsPage) ssoUserCreationCard(connection *entmain.SSOConnection) *widget.Card {
	card := &widget.Card{
		Style:    widget.CardStyleFilled,
		Subhead:  widget.T("New users"),
		Headline: widget.H(widget.HeadingTypeTitleLg, widget.T("Created by owners")),
	}
	if len(connection.UserCreationDomains) == 0 {
		card.SupportingText = widget.T(
			"You can have users created automatically when they sign in with SSO for the first time.",
		)
		if qq.infra.SystemConfig().IsSaaSModeEnabled() {
			card.SupportingText = widget.T(
				"You can have users created automatically when they sign in with SSO for the first time. Every user counts towards the price of your plan.",
			)
		}
		card.Actions = []*widget.Button{
			qq.ssoUserCreationBtn(widget.T("Create users automatically"), connection.UserCreationDomains),
		}
		return card
	}

	card.Headline = widget.H(widget.HeadingTypeTitleLg, widget.T("Created automatically"))
	card.SupportingText = widget.Tf(
		"Users with the email domain %s are created when they sign in with SSO for the first time on the sign-in page of your organization. You receive an email and assign them to Spaces. Deleted users are not created again.",
		strings.Join(connection.UserCreationDomains, ", "),
	)
	card.Actions = []*widget.Button{
		qq.ssoUserCreationBtn(widget.T("Edit"), connection.UserCreationDomains),
		{
			Label:     widget.T("Turn off"),
			StyleType: widget.ButtonStyleTypeOutlined,
			HTMXAttrs: widget.HTMXAttrs{
				HxPost: qq.actions.SetSSOUserCreationCmd.Endpoint(),
				HxVals: util.JSON(qq.actions.SetSSOUserCreationCmd.Data(nil)),
				HxSwap: "none",
			},
		},
	}
	return card
}

func (qq *OrganizationSettingsPage) ssoUserCreationBtn(label *widget.Text, emailDomains []string) *widget.Button {
	return &widget.Button{
		Label:     label,
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: qq.actions.SetSSOUserCreationCmd.ModalLinkAttrs(
			qq.actions.SetSSOUserCreationCmd.Data(emailDomains),
			"",
		),
	}
}

// ssoOffboardingCard tells owners what disabling a user at the provider does not do.
func (qq *OrganizationSettingsPage) ssoOffboardingCard(ctx ctxx.Context) *widget.Card {
	return &widget.Card{
		Style:    widget.CardStyleFilled,
		Subhead:  widget.T("Users who leave"),
		Headline: widget.H(widget.HeadingTypeTitleLg, widget.T("Delete them in SimpleDMS, too")),
		SupportingText: widget.Tf(
			"Disabling a user at the identity provider does not delete them here. Until you delete them, they can stay signed in for up to 1 hour, or 12 hours if the identity provider cannot be reached. Their MCP and WebDAV credentials work for up to %d days. Owners, and users who can still use a password, keep access until you delete them.",
			sso.CredentialConfirmationDays,
		),
		Actions: []*widget.Button{{
			Label:     widget.T("Manage users"),
			StyleType: widget.ButtonStyleTypeOutlined,
			HTMXAttrs: widget.HTMXAttrs{
				HxGet: route2.ManageUsersOfTenant(ctx.TenantCtx().TenantID),
			},
		}},
	}
}

func ssoStatusText(connection *entmain.SSOConnection) *widget.Text {
	switch {
	case connection.VerifiedAt == nil:
		return widget.T("Not tested")
	case connection.IsRequired:
		return widget.T("Required")
	default:
		return widget.T("Optional")
	}
}

func (qq *OrganizationSettingsPage) saveSSOConnectionBtn(label *widget.Text, issuer, clientID string) *widget.Button {
	return &widget.Button{
		Label:     label,
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: qq.actions.SaveSSOConnectionCmd.ModalLinkAttrs(
			qq.actions.SaveSSOConnectionCmd.Data(issuer, clientID),
			"",
		),
	}
}

func (qq *OrganizationSettingsPage) toggleSSORequirementBtn(ctx ctxx.Context, isRequired bool) *widget.Button {
	label := widget.T("Require SSO")
	if isRequired {
		label = widget.T("Make SSO optional")
	}
	return &widget.Button{
		Label:     label,
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: qq.actions.ToggleSSORequirementCmd.ModalLinkAttrs(
			qq.actions.ToggleSSORequirementCmd.Data(!isRequired),
			"",
		),
	}
}

func (qq *OrganizationSettingsPage) deleteSSOConnectionBtn(ctx ctxx.Context) *widget.Button {
	return &widget.Button{
		Label:     widget.T("Remove SSO"),
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: qq.actions.DeleteSSOConnectionCmd.ModalLinkAttrs(
			qq.actions.DeleteSSOConnectionCmd.Data(),
			"",
		),
	}
}

func (qq *OrganizationSettingsPage) deleteTenantBtn(
	ctx ctxx.Context,
	tenantx *entmain.Tenant,
) (*widget.Button, bool) {
	if !qq.infra.SystemConfig().IsSaaSModeEnabled() {
		return nil, false
	}

	endpoint := qq.infra.ManageTenantsDeleteTenantCmdEndpoint()
	if endpoint == "" {
		return nil, false
	}

	tenantm := tenantmodel.NewTenant(tenantx)
	accountm := accountmodel.NewAccount(ctx.MainCtx().Account)
	if !tenantm.IsOwner(accountm) || !tenantm.IsInitialized() {
		return nil, false
	}

	return &widget.Button{
		Label:     widget.T("Delete organization"),
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: endpoint,
			HxVals: util.JSON(map[string]any{"TenantID": tenantx.PublicID.String()}),
			HxConfirm: widget.Tf(
				"Delete the organization «%s»? All its Spaces and files are lost, and all accounts owned by it will be deleted globally. Download a backup first if you still need the files.",
				tenantx.Name,
			).String(ctx),
		},
	}, true
}

func (qq *OrganizationSettingsPage) downloadTenantBackupLink(
	ctx ctxx.Context,
	tenantx *entmain.Tenant,
) (*widget.Button, bool) {
	if !qq.infra.SystemConfig().IsSaaSModeEnabled() {
		return nil, false
	}

	endpoint := qq.infra.ManageTenantsDownloadBackupEndpoint()
	if endpoint == "" {
		return nil, false
	}

	tenantm := tenantmodel.NewTenant(tenantx)
	accountm := accountmodel.NewAccount(ctx.MainCtx().Account)
	if !tenantm.IsOwner(accountm) || !tenantm.IsInitialized() {
		return nil, false
	}

	return &widget.Button{
		// Not a download link, because browsers then drop the page that explains a failure.
		HTMXAttrs: widget.HTMXAttrs{HxBoost: "false"},
		Href:      endpoint + "?tenant_id=" + url.QueryEscape(tenantx.PublicID.String()),
		Label:     widget.T("Download backup"),
		StyleType: widget.ButtonStyleTypeOutlined,
	}, true
}
