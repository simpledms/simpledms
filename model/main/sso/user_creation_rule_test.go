package sso

import (
	"errors"
	"slices"
	"testing"

	"github.com/simpledms/simpledms/db/entmain"
)

func TestUserCreationRule(t *testing.T) {
	const otherIssuer = "https://idp.example.com"
	for name, test := range map[string]struct {
		issuer  string
		domains []string
		user    ProviderUser
		want    bool
	}{
		"matching domain":        {otherIssuer, []string{"example.com"}, ProviderUser{Email: "ada@Example.com"}, true},
		"turned off":             {otherIssuer, nil, ProviderUser{Email: "ada@example.com"}, false},
		"guest":                  {otherIssuer, []string{"example.com"}, ProviderUser{Email: "ada@other.com"}, false},
		"subdomain":              {otherIssuer, []string{"example.com"}, ProviderUser{Email: "ada@sub.example.com"}, false},
		"domain in the name":     {otherIssuer, []string{"example.com"}, ProviderUser{Email: "ada@example.com@other.com"}, false},
		"no name in the email":   {otherIssuer, []string{"example.com"}, ProviderUser{Email: "@example.com"}, false},
		"invalid name":           {otherIssuer, []string{"example.com"}, ProviderUser{Email: "ada lovelace@example.com"}, false},
		"line break":             {otherIssuer, []string{"example.com"}, ProviderUser{Email: "ada\r\nx@example.com"}, false},
		"no email":               {otherIssuer, []string{"example.com"}, ProviderUser{}, false},
		"unverified":             {otherIssuer, []string{"example.com"}, ProviderUser{Email: "ada@example.com", IsEmailUnverified: true}, false},
		"umlaut in ASCII":        {otherIssuer, []string{"müller.ch"}, ProviderUser{Email: "ada@xn--mller-kva.ch"}, true},
		"Google Workspace":       {googleIssuer, []string{"example.com"}, ProviderUser{Email: "ada@example.com", HostedDomain: "example.com"}, true},
		"private Google account": {googleIssuer, []string{"example.com"}, ProviderUser{Email: "ada@example.com"}, false},
		"other Workspace":        {googleIssuer, []string{"example.com"}, ProviderUser{Email: "ada@example.com", HostedDomain: "other.com"}, false},
	} {
		rule := NewUserCreationRule(&entmain.SSOConnection{Issuer: test.issuer, UserCreationDomains: test.domains})
		if got := rule.Allows(&test.user); got != test.want {
			t.Errorf("%s: Allows() = %t, want %t", name, got, test.want)
		}
	}
}

func TestParseEmailDomains(t *testing.T) {
	got, err := ParseEmailDomains(" Example.com, @müller.ch;xn--mller-kva.ch\nexample.com ")
	if want := []string{"example.com", "müller.ch"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("ParseEmailDomains() = %q, %v, want %q", got, err, want)
	}
	if got, err := ParseEmailDomains(" "); err != nil || len(got) != 0 {
		t.Fatalf("expected no domains, got %q, %v", got, err)
	}
	for _, text := range []string{"example", "ada@example.com", "*.example.com", "https://example.com", "exa_mple.com", "example..com"} {
		if got, err := ParseEmailDomains(text); !errors.Is(err, ErrInvalidEmailDomain) {
			t.Errorf("ParseEmailDomains(%q) = %q, %v, want an error", text, got, err)
		}
	}
}
