package i18n

import (
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// Messages that only templates and struct tags use need explicit extraction for the translation catalog.
//
//nolint:unused // gotext discovers these labels without a runtime call.
func templateMessagesGotextHelper() {
	pp := message.NewPrinter(language.English)
	pp.Sprintf("Primary navigation")
	pp.Sprintf("Your browser cannot play this video.")
	pp.Sprintf("Your browser cannot play this audio file.")
	pp.Sprintf("Archives cannot be previewed. Download the file to open it.")
	pp.Sprintf("This file type cannot be previewed. Download the file to open it.")
	pp.Sprintf("Upload failed.")
	pp.Sprintf("The request timed out. Please try again.")
	pp.Sprintf("SimpleDMS could not be reached. Check your connection and try again.")
	pp.Sprintf("Open / close")
	pp.Sprintf("Collapsed sections don't get saved.")
	pp.Sprintf("At least 12 characters")
	pp.Sprintf("Separate multiple domains with commas")
	pp.Sprintf("The backup codes could not be shown. Please regenerate them.")
	pp.Sprintf("This browser does not support passkeys.")
	pp.Sprintf("Passkey sign-in was cancelled.")
	pp.Sprintf("Passkey sign-in failed. Please try again.")
	pp.Sprintf("Passkey confirmation was cancelled.")
	pp.Sprintf("Passkey confirmation failed. Please try again.")
	pp.Sprintf("Passkey registered.")
	pp.Sprintf("This device already has a passkey for your account.")
	pp.Sprintf("Passkey registration was cancelled.")
	pp.Sprintf("Passkey registration failed. Please try again.")
	pp.Sprintf("Please select a tag group.")
	pp.Sprintf("Please select a field.")
	pp.Sprintf("Please select at least one document type.")
	pp.Sprintf("Please select a user.")
	pp.Sprintf("Please select a Space.")
	pp.Sprintf("You are signed out when you close the browser, after 12 hours at the latest. MCP credentials are not available.")
	pp.Sprintf("All users of the organization can send files from their Inboxes to this Space, even if they are not assigned to it.")
	pp.Sprintf("Address of the identity provider that starts with https://, for example https://login.example.com")
	pp.Sprintf("Must be entered again for every change")
	pp.Sprintf("For numbers and amounts, for example km or CHF")
	pp.Sprintf("The app then starts without being unlocked.")
	pp.Sprintf("Trial")
	pp.Sprintf("Pro")
	pp.Sprintf("Unlimited [plan]")
	pp.Sprintf(
		"This PDF cannot be displayed. It may be damaged or need a password. " +
			"Download the file to open it.",
	)
}
