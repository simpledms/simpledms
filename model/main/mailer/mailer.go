package mailer

import (
	"time"

	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/i18n"
	"github.com/simpledms/simpledms/model/main/common/plan"
)

// TODO good location?
type Mailer struct {
	tenantID int64
}

// NewTenantMailer associates notifications with their organization even when sent to a system administrator.
func NewTenantMailer(tenantID int64) *Mailer { return &Mailer{tenantID: tenantID} }

func NewMailer() *Mailer {
	return &Mailer{}
}

func (qq *Mailer) TenantRegistered(
	ctx ctxx.Context,
	adminx *entmain.Account,
	tenantName, accountEmail string,
) {
	ctx = qq.recipientLanguageCtx(ctx, adminx)

	subject := wx.T("New organization registration").String(ctx)
	template := EmailTemplate{
		Title:   subject,
		Heading: subject,
		Content: []ContentBlock{
			TextBlock{Text: wx.Tf("The organization «%s» was registered by %s.", tenantName, accountEmail).String(ctx)},
		},
		Footer: wx.T("This is an automated message, please do not reply.").String(ctx),
	}

	qq.queueMail(ctx, adminx, subject, template)
}

func (qq *Mailer) SignUp(
	ctx ctxx.Context,
	accountx *entmain.Account,
	tmpPassword string,
	expiresAt time.Time,
	signInURL string,
) {
	expiresAt = expiresAt.In(ctx.Location())
	ctx = qq.recipientLanguageCtx(ctx, accountx)

	// wx.T for translations
	subject := wx.T("Welcome to SimpleDMS").String(ctx)
	template := CreateSignUpTemplate(
		ctx,
		tmpPassword,
		qq.formatExpiresAt(ctx, expiresAt),
		signInURL,
	)
	qq.queueMail(ctx, accountx, subject, template)
}

func (qq *Mailer) ResetPassword(
	ctx ctxx.Context,
	accountx *entmain.Account,
	tmpPassword string,
	expiresAt time.Time,
	signInURL string,
) {
	expiresAt = expiresAt.In(ctx.Location())
	ctx = qq.recipientLanguageCtx(ctx, accountx)

	// wx.T for translations
	subject := wx.T("SimpleDMS password reset").String(ctx)
	template := CreateResetPasswordTemplate(
		ctx,
		tmpPassword,
		qq.formatExpiresAt(ctx, expiresAt),
		signInURL,
		accountx.PasswordHash != "",
	)
	qq.queueMail(ctx, accountx, subject, template)
}

// ResetPasswordWithPasskey answers a reset request for an account that signs in with a passkey.
func (qq *Mailer) ResetPasswordWithPasskey(
	ctx ctxx.Context, accountx *entmain.Account, signInURL string,
) {
	ctx = qq.recipientLanguageCtx(ctx, accountx)
	subject := wx.T("SimpleDMS password reset").String(ctx)
	qq.queueMail(ctx, accountx, subject, CreatePasskeyReminderTemplate(ctx, signInURL))
}

func (qq *Mailer) CreateUser(
	ctx ctxx.Context,
	accountx *entmain.Account,
	tmpPassword string,
	expiresAt time.Time,
	signInURL string,
) {
	expiresAt = expiresAt.In(ctx.Location())
	invitation := invitationText(ctx)
	ctx = qq.recipientLanguageCtx(ctx, accountx)

	subject := wx.T("Welcome to SimpleDMS").String(ctx)
	template := CreateUserTemplate(
		ctx, invitation, tmpPassword, qq.formatExpiresAt(ctx, expiresAt), signInURL,
	)
	qq.queueMail(ctx, accountx, subject, template)
}

// CreateSSOUser invites a user whose organization requires SSO, so there is no password.
func (qq *Mailer) CreateSSOUser(ctx ctxx.Context, accountx *entmain.Account, ssoSignInURL string) {
	invitation := invitationText(ctx)
	ctx = qq.recipientLanguageCtx(ctx, accountx)

	subject := wx.T("Welcome to SimpleDMS").String(ctx)
	qq.queueMail(ctx, accountx, subject, CreateSSOUserTemplate(ctx, invitation, ssoSignInURL))
}

// SSOUserCreated tells an owner that the identity provider signed in a new user, who has no access
// to Spaces yet.
func (qq *Mailer) SSOUserCreated(
	ctx ctxx.Context,
	ownerx *entmain.Account,
	accountEmail string,
	tenantName string,
	usersURL string,
) {
	ctx = qq.recipientLanguageCtx(ctx, ownerx)

	subject := wx.T("New user signed in with SSO").String(ctx)
	template := EmailTemplate{
		Title:   subject,
		Heading: subject,
		Content: []ContentBlock{
			TextBlock{Text: wx.Tf(
				"%s signed in to the organization «%s» for the first time. A user account was created automatically.",
				accountEmail,
				tenantName,
			).String(ctx)},
			TextBlock{Text: wx.T("Next, assign the user to a Space.").String(ctx)},
			ActionLinkBlock{Label: wx.T("Manage users").String(ctx), URL: usersURL},
		},
		Footer: wx.T("This is an automated message, please do not reply.").String(ctx),
	}

	qq.queueMail(ctx, ownerx, subject, template)
}

// SSOConnectionChanged tells an owner about a change that decides who can sign in to the
// organization. Without settingsURL, the mail has no link.
func (qq *Mailer) SSOConnectionChanged(
	ctx ctxx.Context,
	ownerx *entmain.Account,
	change *wx.Text,
	settingsURL string,
) {
	ctx = qq.recipientLanguageCtx(ctx, ownerx)

	subject := wx.T("SSO connection changed").String(ctx)
	content := []ContentBlock{
		TextBlock{Text: change.String(ctx)},
		NoteBlock{Text: wx.T(
			"If you did not expect this change, check the SSO settings of the organization immediately.",
		).String(ctx)},
	}
	if settingsURL != "" {
		content = append(content, ActionLinkBlock{
			Label: wx.T("Open organization settings").String(ctx),
			URL:   settingsURL,
		})
	}

	qq.queueMail(ctx, ownerx, subject, EmailTemplate{
		Title:   subject,
		Heading: subject,
		Content: content,
		Footer:  wx.T("This is an automated message, please do not reply.").String(ctx),
	})
}

// CredentialCreated notifies the credential owner so that an unexpected credential can be revoked.
func (qq *Mailer) CredentialCreated(
	ctx ctxx.Context,
	accountx *entmain.Account,
	credentialType string,
	label string,
	tenantName string,
	spaceName string,
) {
	subject := wx.Tf("New %s credential created", credentialType).String(ctx)
	template := EmailTemplate{
		Title:   subject,
		Heading: subject,
		Content: []ContentBlock{
			TextBlock{Text: wx.Tf(
				"The %s credential «%s» was created for your account. It grants access to the Space «%s» of the organization «%s».",
				credentialType,
				label,
				spaceName,
				tenantName,
			).String(ctx)},
			NoteBlock{Text: wx.T(
				"If you did not create this credential, sign in and revoke it immediately.",
			).String(ctx)},
		},
		Footer: wx.T("This is an automated message, please do not reply.").String(ctx),
	}

	qq.queueMail(ctx, accountx, subject, template)
}

// UserCreated notifies the creator so that an account created without their knowledge is noticed.
func (qq *Mailer) UserCreated(
	ctx ctxx.Context,
	creatorx *entmain.Account,
	accountEmail string,
	tenantName string,
	isSSORequired bool,
) {
	receivedText := wx.T("The new user received an email with a temporary password.")
	if isSSORequired {
		receivedText = wx.T("The new user received an email with the link to sign in with SSO.")
	}
	subject := wx.T("New user account created").String(ctx)
	template := EmailTemplate{
		Title:   subject,
		Heading: subject,
		Content: []ContentBlock{
			TextBlock{Text: wx.Tf(
				"A user account for %s was created by you in the organization «%s».",
				accountEmail,
				tenantName,
			).String(ctx)},
			TextBlock{Text: receivedText.String(ctx)},
			NoteBlock{Text: wx.T(
				"If you did not create this user account, sign in and delete it immediately.",
			).String(ctx)},
		},
		Footer: wx.T("This is an automated message, please do not reply.").String(ctx),
	}

	qq.queueMail(ctx, creatorx, subject, template)
}

// RecoveryCodeSignIn notifies the account owner so that a sign-in with a stolen backup code is noticed.
func (qq *Mailer) RecoveryCodeSignIn(
	ctx ctxx.Context,
	accountx *entmain.Account,
	recoveryCodesCount int,
) {
	// The person signing in may not be the owner, so use the owner's language.
	ctx = qq.recipientLanguageCtx(ctx, accountx)

	codesLeft := wx.Tf("%d backup codes left", recoveryCodesCount)
	if recoveryCodesCount == 1 {
		codesLeft = wx.T("1 backup code left")
	}

	subject := wx.T("Backup code used to sign in").String(ctx)
	template := EmailTemplate{
		Title:   subject,
		Heading: subject,
		Content: []ContentBlock{
			TextBlock{Text: wx.T(
				"Your account was signed in with a backup code. Each backup code can be used only once.",
			).String(ctx)},
			TextBlock{Text: codesLeft.String(ctx)},
			NoteBlock{Text: wx.T(
				"If you did not sign in, immediately regenerate your backup codes and delete any passkeys you do not recognize.",
			).String(ctx)},
		},
		Footer: wx.T("This is an automated message, please do not reply.").String(ctx),
	}

	qq.queueMail(ctx, accountx, subject, template)
}

// SignInMethodChanged notifies the account owner so that a change by somebody else is noticed.
func (qq *Mailer) SignInMethodChanged(
	ctx ctxx.Context,
	accountx *entmain.Account,
	change *wx.Text,
) {
	// The person who made the change may not be the owner, so use the owner's language.
	ctx = qq.recipientLanguageCtx(ctx, accountx)

	subject := wx.T("Sign-in method changed").String(ctx)
	template := EmailTemplate{
		Title:   subject,
		Heading: subject,
		Content: []ContentBlock{
			TextBlock{Text: change.String(ctx)},
			NoteBlock{Text: wx.T(
				"If you did not expect this change, somebody else may have access to your account. Reset your password, or delete passkeys you do not recognize and regenerate your backup codes. If you can no longer sign in, contact your administrator.",
			).String(ctx)},
		},
		Footer: wx.T("This is an automated message, please do not reply.").String(ctx),
	}

	qq.queueMail(ctx, accountx, subject, template)
}

// OrganizationPlanChanged tells an owner and the system administrator that the plan, and with
// it the storage quota, of an organization changed.
func (qq *Mailer) OrganizationPlanChanged(
	ctx ctxx.Context,
	receiver *entmain.Account,
	tenantName string,
	previousPlan plan.Plan,
	newPlan plan.Plan,
	changedBy string,
) {
	ctx = qq.recipientLanguageCtx(ctx, receiver)

	subject := wx.T("Organization plan changed").String(ctx)
	template := EmailTemplate{
		Title:   subject,
		Heading: subject,
		Content: []ContentBlock{
			TextBlock{Text: wx.Tf(
				"The plan of the organization «%s» was changed from %s to %s by %s.",
				tenantName,
				wx.T(previousPlan.FormLabel()).String(ctx),
				wx.T(newPlan.FormLabel()).String(ctx),
				changedBy,
			).String(ctx)},
		},
		Footer: wx.T("This is an automated message, please do not reply.").String(ctx),
	}

	qq.queueMail(ctx, receiver, subject, template)
}

// recipientLanguageCtx returns ctx with the recipient's selected language, leaving the request's language unchanged.
func (qq *Mailer) recipientLanguageCtx(ctx ctxx.Context, accountx *entmain.Account) ctxx.Context {
	mailCtx := *ctx.VisitorCtx()
	mailCtx.Printer = i18n.NewI18n().Printer(accountx.Language.Tag())
	mailCtx.LanguageBCP47 = accountx.Language.Tag().String()
	return &mailCtx
}

func (qq *Mailer) formatExpiresAt(ctx ctxx.Context, expiresAt time.Time) string {
	// The recipient can be in another time zone than the person who triggered the mail.
	return i18n.FormatDateTime(expiresAt, ctx.VisitorCtx().LanguageBCP47) +
		" (" + expiresAt.Format("MST") + ")"
}

// queueMail stores the mail with HTML and plain text versions of template for sending.
func (qq *Mailer) queueMail(
	ctx ctxx.Context,
	receiver *entmain.Account,
	subject string,
	template EmailTemplate,
) {
	create := ctx.VisitorCtx().MainTx.Mail.Create()
	if qq.tenantID != 0 {
		create.SetTenantID(qq.tenantID)
	}
	create.
		SetSubject(subject).
		SetBody(template.RenderPlainText(ctx)).
		SetHTMLBody(template.RenderHTML(ctx)).
		SetReceiver(receiver).
		SaveX(ctx)
}
