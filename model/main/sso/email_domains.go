package sso

import (
	"slices"
	"strings"

	"golang.org/x/net/idna"
)

// ParseEmailDomains reads domains that are separated by commas or white space.
func ParseEmailDomains(text string) ([]string, error) {
	domains := []string{}
	for _, value := range strings.FieldsFunc(text, isDomainSeparator) {
		domain, err := normalizeEmailDomain(strings.TrimPrefix(value, "@"))
		if err != nil {
			return nil, err
		}
		if !slices.Contains(domains, domain) {
			domains = append(domains, domain)
		}
	}
	return domains, nil
}

func isDomainSeparator(char rune) bool {
	return strings.ContainsRune(",; \t\r\n", char)
}

// normalizeEmailDomain returns one spelling for domains with umlauts, which providers and owners
// can also write in their ASCII form.
func normalizeEmailDomain(domain string) (string, error) {
	labels := strings.Split(domain, ".")
	if len(labels) < 2 || slices.Contains(labels, "") {
		return "", ErrInvalidEmailDomain
	}
	if _, err := idna.Lookup.ToASCII(domain); err != nil {
		return "", ErrInvalidEmailDomain
	}
	normalized, err := idna.Lookup.ToUnicode(domain)
	if err != nil {
		return "", ErrInvalidEmailDomain
	}
	return normalized, nil
}
