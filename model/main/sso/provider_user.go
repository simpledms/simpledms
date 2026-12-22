package sso

import (
	"slices"
	"strings"

	"golang.org/x/net/idna"
)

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

// EmailSpellings returns the email as the provider sent it, followed by the other ways to write
// its domain. Owners type domains with umlauts, while many providers send the ASCII form.
func (qq *ProviderUser) EmailSpellings() []string {
	spellings := []string{qq.Email}
	name, domain, _ := strings.Cut(qq.Email, "@")
	if domain == "" {
		return spellings
	}
	for _, convert := range []func(string) (string, error){idna.Lookup.ToUnicode, idna.Lookup.ToASCII} {
		converted, err := convert(domain)
		if err != nil {
			continue
		}
		spelling := name + "@" + converted
		isKnown := slices.ContainsFunc(spellings, func(known string) bool {
			return strings.EqualFold(known, spelling)
		})
		if !isKnown {
			spellings = append(spellings, spelling)
		}
	}
	return spellings
}
