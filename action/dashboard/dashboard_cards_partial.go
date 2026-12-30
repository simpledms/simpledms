package dashboard

import (
	"log"
	"strings"

	"github.com/simpledms/simpledms/action/auth"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/passkeycredential"
	maintenant "github.com/simpledms/simpledms/db/entmain/tenant"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/sso"
	"github.com/simpledms/simpledms/model/main/tenantaccess"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type DashboardCardsPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewDashboardCardsPartial(infra *common.Infra, actions *Actions) *DashboardCardsPartial {
	config := actionx.NewConfig(
		actions.Route("dashboard-cards-partial"),
		true,
	).EnableSetupSessionAccess()
	return &DashboardCardsPartial{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *DashboardCardsPartial) Data() *DashboardCardsPartialData {
	return &DashboardCardsPartialData{}
}

func (qq *DashboardCardsPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	widget, err := qq.Widget(ctx)
	if err != nil {
		log.Println(err)
		return err
	}

	return qq.infra.Renderer().Render(
		rw,
		ctx,
		widget,
	)
}

// guidelines:
// most important card should always be in front, for example `set password` if not set yet
// or `manage spaces` if no space exists yet
func (qq *DashboardCardsPartial) Widget(ctx ctxx.Context) (renderable.Renderable, error) {
	accountm := account.NewAccount(ctx.MainCtx().Account)
	isEnrollmentRequired, err := accountm.IsTenantPasskeyEnrollmentRequired(ctx)
	if err != nil {
		log.Println(err)
	}
	if isEnrollmentRequired {
		return qq.setupRequiredWidget(ctx), nil
	}

	grids, err := qq.DashboardGrids(ctx)
	if err != nil {
		return nil, err
	}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: qq.id(),
		},
		GapY: true,
		HTMXAttrs: widget.HTMXAttrs{
			HxTrigger: event.HxTrigger(
				event.InitialPasswordSet,
				event.TemporaryPasswordCleared,
				event.PasswordChanged,
				event.AccountUpdated,
				event.SpaceCreated,
				event.SpaceUpdated,
				event.SpaceDeleted,
			),
			HxPost:   qq.Endpoint(),
			HxVals:   util.JSON(qq.Data()),
			HxTarget: "#" + qq.id(),
			HxSelect: "#" + qq.id(),
			HxSwap:   "outerHTML",
		},
		Child: grids,
	}, nil
}

// DashboardGrids is shown to accounts without an initialized organization, the others are
// redirected to their organization's page, see DashboardPage.
func (qq *DashboardCardsPartial) DashboardGrids(ctx ctxx.Context) ([]*widget.Grid, error) {
	var grids []*widget.Grid

	if openTaskCards := qq.OpenTaskCards(ctx); len(openTaskCards) > 0 {
		grids = append(grids, &widget.Grid{
			Heading:  widget.H(widget.HeadingTypeTitleMd, widget.T("Open tasks")),
			Children: openTaskCards,
		})
	}

	mainCtx := ctx.MainCtx()
	// not initialized organizations have no database yet, thus no Spaces to list
	pendingTenants, err := mainCtx.MainTx.Account.QueryTenants(mainCtx.Account).
		Where(maintenant.InitializedAtIsNil(), maintenant.DeletedAtIsNil()).
		Order(maintenant.ByName()).
		All(ctx)
	if err != nil {
		log.Println(err)
		return nil, err
	}

	accessService := tenantaccess.NewTenantAccessService()
	for _, tenantx := range pendingTenants {
		hasAccess, err := accessService.HasActiveTenantAssignmentForTenant(ctx, mainCtx.MainTx, mainCtx.Account.ID, tenantx.ID)
		if err != nil {
			log.Println(err)
			return nil, err
		}
		if !hasAccess {
			continue
		}
		grids = append(grids, &widget.Grid{
			Heading:  widget.Hf(widget.HeadingTypeTitleMd, "Organization «%s»", tenantx.Name),
			Children: []*widget.Card{qq.notInitializedCard()},
		})
	}

	return grids, nil
}

// OpenTaskCards lists the account's open tasks, such as setting a password.
func (qq *DashboardCardsPartial) OpenTaskCards(ctx ctxx.Context) []*widget.Card {
	var cards []*widget.Card
	accountm := account.NewAccount(ctx.MainCtx().Account)
	if qq.signInRequirement(ctx).IsSSORequired || accountm.Data.PasskeyLoginEnabled {
		// passwords do not work
		return nil
	}
	if accountm.HasPassword() {
		// only if main password is already set
		if accountm.HasTemporaryPassword() {
			cards = append(cards, qq.clearTemporaryPasswordCard(ctx))
		}
	} else {
		cards = append(cards, qq.setPasswordCard(ctx))
	}
	return cards
}

func (qq *DashboardCardsPartial) signInRequirement(ctx ctxx.Context) sso.SignInRequirement {
	mainCtx := ctx.MainCtx()
	if !auth.CanUseSSO(mainCtx.Account, qq.infra.SystemConfig().IsSaaSModeEnabled()) {
		return sso.SignInRequirement{}
	}
	requirement, err := sso.NewConnectionService().Requirement(ctx, mainCtx.MainTx, mainCtx.Account.ID)
	if err != nil {
		log.Println(err)
	}
	return requirement
}

func (qq *DashboardCardsPartial) AccountGrids(ctx ctxx.Context) ([]*widget.Grid, error) {
	// Set a password, or replace a temporary one. The button below changes a password.
	accountCards := qq.OpenTaskCards(ctx)
	var accountCardsBtns []*widget.Button
	accountm := account.NewAccount(ctx.MainCtx().Account)
	passkeyCredentials := ctx.MainCtx().MainTx.PasskeyCredential.Query().
		Where(passkeycredential.AccountID(ctx.MainCtx().Account.ID)).
		AllX(ctx)
	requirement := qq.signInRequirement(ctx)
	canUsePasskey := !requirement.IsSSORequired || requirement.IsOwner

	if accountm.HasPassword() && !accountm.HasTemporaryPassword() && len(passkeyCredentials) == 0 &&
		!requirement.IsSSORequired {
		accountCardsBtns = append(accountCardsBtns, qq.changePasswordBtn(ctx))
	}
	if btn, ok := qq.editAccountBtn(ctx); ok {
		accountCardsBtns = append(accountCardsBtns, btn)
	}

	if len(passkeyCredentials) == 0 && canUsePasskey {
		accountCards = append(accountCards, &widget.Card{
			Style:          widget.CardStyleFilled,
			Headline:       widget.H(widget.HeadingTypeTitleLg, widget.T("No passkeys registered")),
			Subhead:        widget.T("Passkeys"),
			SupportingText: widget.T("Register a passkey to enable passwordless sign in."),
			Actions: []*widget.Button{
				qq.registerPasskeyBtn(ctx, widget.ButtonStyleTypeTonal),
			},
		})
	} else if len(passkeyCredentials) > 0 {
		recoveryCodesCount := len(accountm.Data.PasskeyRecoveryCodeHashes)
		accountCards = append(accountCards, qq.recoveryCodesLeftCard(ctx, recoveryCodesCount))

		for _, credentialx := range passkeyCredentials {
			accountCards = append(accountCards, qq.passkeyCredentialCard(
				ctx, credentialx, len(passkeyCredentials) == 1,
			))
		}

		if len(passkeyCredentials) == 1 && canUsePasskey {
			accountCards = append(accountCards, &widget.Card{
				Style:          widget.CardStyleFilled,
				Headline:       widget.H(widget.HeadingTypeTitleLg, widget.T("Add a backup passkey")),
				Subhead:        widget.T("Passkey recommendation"),
				SupportingText: widget.T("Set up a second passkey on another device as backup in case one device is lost."),
				HTMXAttrs:      qq.registerPasskeyHTMXAttrs(),
			})
		}

		if canUsePasskey {
			accountCardsBtns = append(
				accountCardsBtns,
				qq.registerPasskeyBtn(ctx, widget.ButtonStyleTypeOutlined),
			)
		}
	}

	if len(passkeyCredentials) > 0 && canUsePasskey {
		accountCardsBtns = append(
			accountCardsBtns,
			&widget.Button{
				Label:     widget.T("Regenerate backup codes"),
				StyleType: widget.ButtonStyleTypeOutlined,
				HTMXAttrs: qq.actions.AuthActions.RegeneratePasskeyCodesCmd.ModalLinkAttrs(
					qq.actions.AuthActions.RegeneratePasskeyCodesCmd.Data(),
					"",
				),
			},
		)
	}

	if ctx.MainCtx().Account.Role == mainrole.Supporter {
		// Supporters cannot open the system settings, where admins find this card.
		accountCards = append(accountCards, qq.userBackupCodesCard())
	}

	accountHeading := widget.Tf("Account «%s»", ctx.MainCtx().Account.Email.String())
	if owningTenantName, ok := qq.owningTenantName(ctx); ok {
		accountHeading = widget.Tf(
			"Account «%s», owned by «%s»",
			ctx.MainCtx().Account.Email.String(),
			owningTenantName,
		)
	}

	return []*widget.Grid{{
		// TODO show Name and email?
		Heading:  widget.H(widget.HeadingTypeTitleMd, accountHeading),
		Children: accountCards,
		Actions: &widget.Row{
			Wrap:     true,
			Children: accountCardsBtns,
		},
	}}, nil
}

func (qq *DashboardCardsPartial) SystemGrids(ctx ctxx.Context) []*widget.Grid {
	if ctx.MainCtx().Account.Role != mainrole.Admin {
		return []*widget.Grid{}
	}

	return []*widget.Grid{{
		Heading:  widget.H(widget.HeadingTypeTitleMd, widget.T("System")), // TODO admin, system or app?
		Children: []*widget.Card{qq.appStatusCard(ctx), qq.uploadLimitCard(ctx), qq.userBackupCodesCard()},
	}}
}

func (qq *DashboardCardsPartial) userBackupCodesCard() *widget.Card {
	return &widget.Card{
		Style:          widget.CardStyleFilled,
		Subhead:        widget.T("Passkeys"),
		Headline:       widget.H(widget.HeadingTypeTitleLg, widget.T("Backup codes for users")),
		SupportingText: widget.T("For users who lost their passkey and have no backup codes left."),
		Actions: []*widget.Button{{
			Label:     widget.T("Create backup codes"),
			StyleType: widget.ButtonStyleTypeOutlined,
			HTMXAttrs: qq.actions.AuthActions.AdminPasskeyRecoveryCmd.ModalLinkAttrs(
				qq.actions.AuthActions.AdminPasskeyRecoveryCmd.Data(""), "",
			),
		}},
	}
}

func (qq *DashboardCardsPartial) setupRequiredWidget(ctx ctxx.Context) *widget.Container {
	grids := []*widget.Grid{{
		Heading: widget.H(widget.HeadingTypeTitleMd, widget.Tf("Account «%s»", ctx.MainCtx().Account.Email.String())),
		Children: []*widget.Card{
			{
				Style:          widget.CardStyleFilled,
				Headline:       widget.H(widget.HeadingTypeTitleLg, widget.T("Passkey setup required")),
				Subhead:        widget.T("Passkeys"),
				SupportingText: widget.T("Your organization requires passkey sign-in. Register a passkey to continue."),
				Actions: []*widget.Button{
					qq.registerPasskeyBtn(ctx, widget.ButtonStyleTypeTonal),
				},
			},
		},
	}}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: qq.id(),
		},
		GapY: true,
		HTMXAttrs: widget.HTMXAttrs{
			HxTrigger: event.HxTrigger(
				event.AccountUpdated,
			),
			HxPost:   qq.Endpoint(),
			HxVals:   util.JSON(qq.Data()),
			HxTarget: "#" + qq.id(),
			HxSelect: "#" + qq.id(),
			HxSwap:   "outerHTML",
		},
		Child: grids,
	}
}

func (qq *DashboardCardsPartial) recoveryCodesLeftCard(ctx ctxx.Context, recoveryCodesCount int) *widget.Card {
	headline := widget.Tf("%d backup codes left", recoveryCodesCount)
	if recoveryCodesCount == 1 {
		headline = widget.T("1 backup code left")
	}
	return &widget.Card{
		Style:    widget.CardStyleFilled,
		Headline: widget.H(widget.HeadingTypeTitleLg, headline),
		Subhead:  widget.T("Passkeys"),
	}
}

func (qq *DashboardCardsPartial) registerPasskeyBtn(ctx ctxx.Context, styleType widget.ButtonStyleType) *widget.Button {
	return &widget.Button{
		Label:     widget.T("Register passkey"),
		StyleType: styleType,
		HTMXAttrs: qq.registerPasskeyHTMXAttrs(),
	}
}

func (qq *DashboardCardsPartial) registerPasskeyHTMXAttrs() widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxPost: qq.actions.AuthActions.PasskeyRegisterDialog.EndpointWithParams(
			actionx.ResponseWrapperDialog,
			"",
		),
		HxVals:        util.JSON(qq.actions.AuthActions.PasskeyRegisterDialog.Data()),
		LoadInPopover: true,
	}
}

func (qq *DashboardCardsPartial) notInitializedCard() *widget.Card {
	return &widget.Card{
		Style:          widget.CardStyleFilled,
		Headline:       widget.H(widget.HeadingTypeTitleLg, widget.T("Not initialized")),
		Subhead:        widget.T("Please wait"),
		SupportingText: widget.T("The organization is not initialized yet, please wait until the initialization is complete."),
		Actions: []*widget.Button{{
			Label:     widget.T("Refresh"),
			StyleType: widget.ButtonStyleTypeOutlined,
			HTMXAttrs: widget.HTMXAttrs{
				// leads to the organization's page once it is initialized
				HxGet: route2.Dashboard(),
			},
		}},
	}
}

/*func (qq *DashboardCardsPartial) changePasswordCard(ctx ctxx.Context) *wx.Card {
	return &wx.Card{
		Style:    wx.CardStyleFilled,
		Headline: wx.H(wx.HeadingTypeTitleLg, wx.T("Change password")),
		// Subhead:  wx.T("Account"), // TODO or Account settings / Security / Account security?
		Actions: qq.changePasswordBtn(),
	}
}*/

func (qq *DashboardCardsPartial) changePasswordBtn(ctx ctxx.Context) *widget.Button {
	return &widget.Button{
		Label:     widget.T("Change password"),
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: qq.actions.AuthActions.ChangePasswordCmd.ModalLinkAttrs(
			qq.actions.AuthActions.ChangePasswordCmd.Data("", "", ""),
			"",
		),
	}
}

func (qq *DashboardCardsPartial) owningTenantName(ctx ctxx.Context) (string, bool) {
	owningTenantx, err := tenantaccess.NewTenantAccessService().ActiveOwningTenant(
		ctx,
		ctx.MainCtx().MainTx,
		ctx.MainCtx().Account.ID,
	)
	if err != nil {
		log.Println("failed to query owning tenant", ctx.MainCtx().Account.ID, err)
		return "", false
	}

	return owningTenantx.Name, true
}

/*func (qq *DashboardCardsPartial) deleteAccountCard(ctx ctxx.Context) *wx.Card {
	return &wx.Card{
		Style:    wx.CardStyleFilled,
		Headline: wx.H(wx.HeadingTypeTitleLg, wx.T("Delete account")),
		// Subhead:  wx.T("Account"),
		Actions: qq.deleteAccountBtn(ctx),
	}
}*/

func (qq *DashboardCardsPartial) id() string {
	return "dashboardCards"
}

func (qq *DashboardCardsPartial) setPasswordCard(ctx ctxx.Context) *widget.Card {
	// TODO highlight important cards
	return &widget.Card{
		Style:          widget.CardStyleFilled,
		Headline:       widget.H(widget.HeadingTypeTitleLg, widget.T("No password set")),
		Subhead:        widget.T("Account"),
		SupportingText: widget.T("Set a password to secure your account."),
		Actions: []*widget.Button{
			{
				Label:     widget.T("Set password now"),
				StyleType: widget.ButtonStyleTypeTonal,
				HTMXAttrs: qq.actions.AuthActions.SetInitialPasswordCmd.ModalLinkAttrs(
					qq.actions.AuthActions.SetInitialPasswordCmd.Data("", ""),
					"",
				),
			},
		},
	}
}

/*
func (qq *DashboardCardsPartial) editAccountCard(ctx ctxx.Context) *wx.Card {
	// TODO highlight important cards
	return &wx.Card{
		Style:    wx.CardStyleFilled,
		Headline: wx.H(wx.HeadingTypeTitleLg, wx.T("Edit account")),
		// Subhead:  wx.T("Account"),
		Actions: qq.editAccountBtn(ctx),
	}
}
*/

func (qq *DashboardCardsPartial) editAccountBtn(ctx ctxx.Context) (*widget.Button, bool) {
	return &widget.Button{
		Label:     widget.T("Edit account"),
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: qq.actions.AuthActions.EditAccountCmd.ModalLinkAttrs(
			qq.actions.AuthActions.EditAccountCmd.Data(
				ctx.MainCtx().Account.PublicID.String(),
				ctx.MainCtx().Account.Language,
				ctx.MainCtx().Account.SubscribedToNewsletterAt != nil,
			),
			"",
		),
	}, true
}

func (qq *DashboardCardsPartial) clearTemporaryPasswordCard(ctx ctxx.Context) *widget.Card {
	return &widget.Card{
		Style:          widget.CardStyleFilled,
		Headline:       widget.H(widget.HeadingTypeTitleLg, widget.T("Active temporary password")),
		Subhead:        widget.T("Account"),
		SupportingText: widget.T("Your account has an active temporary password. Please change your password or clear the temporary password as soon as possible to secure your account."),
		Actions: []*widget.Button{
			{
				Label:     widget.T("Change password"),
				StyleType: widget.ButtonStyleTypeTonal,
				HTMXAttrs: qq.actions.AuthActions.ChangePasswordCmd.ModalLinkAttrs(
					qq.actions.AuthActions.ChangePasswordCmd.Data("", "", ""),
					"",
				),
			},
			{
				Label:     widget.T("Clear temporary password"),
				StyleType: widget.ButtonStyleTypeOutlined,
				HTMXAttrs: qq.actions.AuthActions.ClearTemporaryPasswordCmd.ModalLinkAttrs(
					qq.actions.AuthActions.ClearTemporaryPasswordCmd.Data(),
					"",
				),
			},
		},
	}
}

func (qq *DashboardCardsPartial) appStatusCard(ctx ctxx.Context) *widget.Card {
	var actions []*widget.Button
	supportingText := widget.T("The app is unlocked and not protected by a passphrase.")
	label := widget.T("Set passphrase")
	styleType := widget.ButtonStyleTypeTonal

	if qq.infra.SystemConfig().IsIdentityEncryptedWithPassphrase() {
		supportingText = widget.T("The app is unlocked and protected by a passphrase.")
		label = widget.T("Change passphrase")
		styleType = widget.ButtonStyleTypeOutlined
	}

	actions = append(actions, &widget.Button{
		Label:     label,
		StyleType: styleType,
		HTMXAttrs: qq.actions.AdminActions.ChangePassphraseCmd.ModalLinkAttrs(
			qq.actions.AdminActions.ChangePassphraseCmd.Data(), ""),
	})

	if qq.infra.SystemConfig().IsIdentityEncryptedWithPassphrase() {
		actions = append(actions, &widget.Button{
			Label:     widget.T("Remove passphrase"),
			StyleType: widget.ButtonStyleTypeOutlined,
			HTMXAttrs: qq.actions.AdminActions.RemovePassphraseCmd.ModalLinkAttrs(
				qq.actions.AdminActions.RemovePassphraseCmd.Data(), ""),
		})
	}

	return &widget.Card{
		Style:    widget.CardStyleFilled,
		Headline: widget.H(widget.HeadingTypeTitleLg, widget.T("App status")),
		// Subhead:        wx.T("Admin"),
		SupportingText: supportingText,
		Actions:        actions,
	}

}

func (qq *DashboardCardsPartial) passkeyCredentialCard(
	ctx ctxx.Context,
	credentialx *entmain.PasskeyCredential,
	isLastPasskey bool,
) *widget.Card {
	supportingText := widget.Tf("Created: %s",
		ctx.VisitorCtx().FormatDateTime(credentialx.CreatedAt))
	if credentialx.LastUsedAt != nil {
		supportingText = widget.Tf("Last used: %s",
			ctx.VisitorCtx().FormatDateTime(*credentialx.LastUsedAt))
	}

	credentialName := strings.TrimSpace(credentialx.Name)
	if credentialName == "" {
		credentialName = widget.T("Passkey").String(ctx)
	}

	return &widget.Card{
		Style:          widget.CardStyleFilled,
		Headline:       widget.H(widget.HeadingTypeTitleLg, widget.Tu(credentialName)),
		Subhead:        widget.T("Passkey"),
		SupportingText: supportingText,
		ContextMenu: NewPasskeyContextMenuWidget(qq.actions).Widget(
			credentialx.PublicID.String(), credentialName, isLastPasskey,
		),
	}
}

func (qq *DashboardCardsPartial) uploadLimitCard(ctx ctxx.Context) *widget.Card {
	data := qq.actions.AdminActions.SetGlobalUploadLimitForm.Data()
	limit := widget.T("Unlimited")
	if !data.IsUnlimited {
		limit = widget.Tuf("%d MiB", data.MaxUploadSizeMib)
	}
	return &widget.Card{
		Style:    widget.CardStyleFilled,
		Subhead:  widget.T("Maximum file size"),
		Headline: widget.H(widget.HeadingTypeTitleLg, limit),
		Actions: []*widget.Button{{
			Label:     widget.T("Manage upload limit"),
			StyleType: widget.ButtonStyleTypeOutlined,
			HTMXAttrs: qq.actions.AdminActions.SetGlobalUploadLimitForm.ModalLinkAttrs(data, ""),
		}},
	}
}
