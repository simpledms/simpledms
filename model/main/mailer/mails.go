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

func CreateUserTemplate(ctx ctxx.Context, tmpPassword string, expiresAt, signInURL string) EmailTemplate {
	title := wx.T("Welcome to SimpleDMS").String(ctx)
	heading := title
	footer := wx.T("This is an automated message, please do not reply.").String(ctx)

	content := []ContentBlock{invitationBlock(ctx)}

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
func CreateSSOUserTemplate(ctx ctxx.Context, ssoSignInURL string) EmailTemplate {
	title := wx.T("Welcome to SimpleDMS").String(ctx)
	return EmailTemplate{
		Title:   title,
		Heading: title,
		Content: []ContentBlock{
			invitationBlock(ctx),
			TextBlock{Text: wx.T("Sign in with the account of your organization.").String(ctx)},
			ActionLinkBlock{
				Label: wx.T("Sign in with SSO").String(ctx),
				URL:   ssoSignInURL,
			},
		},
		Footer: wx.T("This is an automated message, please do not reply.").String(ctx),
	}
}

func invitationBlock(ctx ctxx.Context) TextBlock {
	accountm := account.NewAccount(ctx.MainCtx().Account)
	if ctx.IsTenantCtx() {
		return TextBlock{Text: wx.Tf(
			"«%s» invited you to the tenant «%s».",
			accountm.Name(),
			tenant.NewTenant(ctx.TenantCtx().Tenant).Name(),
		).String(ctx)}
	}
	return TextBlock{Text: wx.Tf(
		"«%s» invited you.",
		accountm.Name(),
	).String(ctx)}
}
