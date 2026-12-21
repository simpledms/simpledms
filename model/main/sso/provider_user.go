package sso

// ProviderUser is the user a provider authenticated.
type ProviderUser struct {
	Subject string
	// Email is empty if the provider does not share it.
	Email string
	// IsEmailUnverified is true only if the provider says so. Some providers, for example
	// Entra ID, do not report the verification by default.
	IsEmailUnverified bool
	// FirstName and LastName are empty if the provider does not share them.
	FirstName string
	LastName  string
	// HostedDomain is the Google Workspace domain that manages the user.
	HostedDomain string
}
