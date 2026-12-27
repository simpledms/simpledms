package mailer

import (
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/account"
	"github.com/simpledms/simpledms/model/main/tenant"
)

const changePasswordReminder = "Please sign in and change your password as soon as possible."

// CreateSignUpTemplate creates a template for the signup email
func CreateSignUpTemplate(ctx ctxx.Context, tmpPassword string, expiresAt, signInURL string) EmailTemplate {
	title := wx.T("Welcome to SimpleDMS").String(ctx)
	heading := title
	footer := wx.T("This is an automated message, please do not reply.").String(ctx)

	content := []ContentBlock{
		TextBlock{Text: wx.T("Your account has been created successfully.").String(ctx)},
		NewPasswordBlock(tmpPassword),
		NewExpiryBlock(expiresAt),
		TextBlock{Text: wx.T(changePasswordReminder).String(ctx)},
	}
	if signInURL != "" {
		content = append(content, ActionLinkBlock{
			Label: wx.T("Open sign in page").String(ctx),
			URL:   signInURL,
		})
	}

	return EmailTemplate{
		Title:   title,
		Heading: heading,
		Content: content,
		Footer:  footer,
	}
}

// CreateResetPasswordTemplate creates a template for the password reset email
func CreateResetPasswordTemplate(ctx ctxx.Context, tmpPassword string, expiresAt, signInURL string) EmailTemplate {
	title := wx.T("SimpleDMS password reset").String(ctx)
	heading := title
	footer := wx.T("This is an automated message, please do not reply.").String(ctx)

	content := []ContentBlock{
		TextBlock{Text: wx.T("A password reset has been requested for your account.").String(ctx)},
		PasswordBlock{Password: tmpPassword},
		ExpiryBlock{ExpiresAt: expiresAt},
		NoteBlock{Text: wx.T("Your old password will still work until you change it.").String(ctx)},
		TextBlock{Text: wx.T(changePasswordReminder).String(ctx)},
		TextBlock{Text: wx.T("If you did not request this, you can ignore this email.").String(ctx)},
	}
	if signInURL != "" {
		content = append(content, ActionLinkBlock{
			Label: wx.T("Open sign in page").String(ctx),
			URL:   signInURL,
		})
	}

	return EmailTemplate{
		Title:   title,
		Heading: heading,
		Content: content,
		Footer:  footer,
	}
}

func CreateUserTemplate(
	ctx ctxx.Context,
	invitation *wx.Text,
	tmpPassword, expiresAt, signInURL string,
) EmailTemplate {
	title := wx.T("Welcome to SimpleDMS").String(ctx)
	heading := title
	footer := wx.T("This is an automated message, please do not reply.").String(ctx)

	content := []ContentBlock{TextBlock{Text: invitation.String(ctx)}}

	/*
		if customMessage != "" {
			content = append(content, TextBlock{Text: customMessage})
		}
	*/

	content = append(content,
		NewPasswordBlock(tmpPassword),
		NewExpiryBlock(expiresAt),
		TextBlock{Text: wx.T(changePasswordReminder).String(ctx)},
		// TODO hint if not signed up yourself, report as abuse...
	)

	if signInURL != "" {
		content = append(content, ActionLinkBlock{
			Label: wx.T("Open sign in page").String(ctx),
			URL:   signInURL,
		})
	}

	return EmailTemplate{
		Title:   title,
		Heading: heading,
		Content: content,
		Footer:  footer,
	}
}

// CreateSSOUserTemplate creates an invitation without a password.
func CreateSSOUserTemplate(
	ctx ctxx.Context, invitation *wx.Text, ssoSignInURL string,
) EmailTemplate {
	title := wx.T("Welcome to SimpleDMS").String(ctx)
	return EmailTemplate{
		Title:   title,
		Heading: title,
		Content: []ContentBlock{
			TextBlock{Text: invitation.String(ctx)},
			TextBlock{Text: wx.T("Sign in with the account of your organization.").String(ctx)},
			ActionLinkBlock{
				Label: wx.T("Sign in with SSO").String(ctx),
				URL:   ssoSignInURL,
			},
		},
		Footer: wx.T("This is an automated message, please do not reply.").String(ctx),
	}
}

// invitationText names the inviting account, so it needs the context of that account. The context
// of the recipient only decides the language.
func invitationText(inviterCtx ctxx.Context) *wx.Text {
	accountm := account.NewAccount(inviterCtx.MainCtx().Account)
	if inviterCtx.IsTenantCtx() {
		return wx.Tf(
			"«%s» invited you to the organization «%s».",
			accountm.Name(),
			tenant.NewTenant(inviterCtx.TenantCtx().Tenant).Name(),
		)
	}
	return wx.Tf("«%s» invited you.", accountm.Name())
}
