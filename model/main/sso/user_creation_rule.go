package sso

import (
	"net/mail"
	"slices"
	"strings"

	"github.com/simpledms/simpledms/db/entmain"
)

const googleIssuer = "https://accounts.google.com"

// UserCreationRule decides whose user may be created at the first sign-in.
type UserCreationRule struct {
	issuer  string
	domains []string
}

func NewUserCreationRule(connection *entmain.SSOConnection) *UserCreationRule {
	return &UserCreationRule{
		issuer:  connection.Issuer,
		domains: connection.UserCreationDomains,
	}
}

// Allows limits the creation to the organization's email domains, because a provider can also
// sign in guests and, depending on its settings, anybody.
func (qq *UserCreationRule) Allows(user *ProviderUser) bool {
	if user.IsEmailUnverified {
		return false
	}
	// An owner's form checks the email. Here it comes from the provider.
	if address, err := mail.ParseAddress(user.Email); err != nil || address.Address != user.Email {
		return false
	}
	_, emailDomain, _ := strings.Cut(user.Email, "@")
	if !qq.includes(emailDomain) {
		return false
	}
	// Anybody can open a private Google account with the address of an organization and keep it
	// after leaving. Only accounts the organization manages have a hosted domain.
	return qq.issuer != googleIssuer || qq.includes(user.HostedDomain)
}

func (qq *UserCreationRule) includes(domain string) bool {
	normalized, err := normalizeEmailDomain(domain)
	return err == nil && slices.Contains(qq.domains, normalized)
}
