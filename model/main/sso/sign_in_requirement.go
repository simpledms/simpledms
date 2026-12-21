package sso

import "time"

// CredentialConfirmationDays is how long MCP and WebDAV credentials work after the provider last
// confirmed their user. Devices cannot pass through the provider themselves.
const CredentialConfirmationDays = 7

// SignInRequirement is the sign-in rule for an account. It comes from the owning organization.
type SignInRequirement struct {
	// IsSSORequired is true if the organization requires SSO, and also for users who signed in
	// with SSO before. Otherwise a user disabled at the provider could get in with a password.
	IsSSORequired bool
	// IsOwner is true for owners of the owning organization. They keep passkeys and backup
	// codes as a way in when the provider fails.
	IsOwner bool
	// ConfirmedAt is when the provider last confirmed the user, or nil if it never did.
	ConfirmedAt *time.Time
}

// AreCredentialsAllowed reports whether the account's MCP and WebDAV credentials work. Owners
// are exempt, because they can sign in without the provider too.
func (qq SignInRequirement) AreCredentialsAllowed() bool {
	if !qq.IsSSORequired || qq.IsOwner {
		return true
	}
	return qq.ConfirmedAt != nil &&
		time.Now().Before(qq.ConfirmedAt.AddDate(0, 0, CredentialConfirmationDays))
}
