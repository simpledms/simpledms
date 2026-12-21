package sso

import (
	"errors"
	"testing"
)

func TestValidateIssuerAllowsHTTPOnlyForLoopback(t *testing.T) {
	for _, test := range []struct {
		issuer         string
		isValidLocally bool
		isValidInSaaS  bool
	}{
		{"https://idp.example.com/tenant/v2.0", true, true},
		{"http://localhost:8080/realms/test", true, false},
		{"https://127.0.0.1", true, false},
		{"https://[::1]", true, false},
		{"http://idp.example.com", false, false},
		{"https://user:secret@idp.example.com", false, false},
		{"https://idp.example.com?tenant=1", false, false},
		{"https://idp.example.com#tenant", false, false},
		{"file:///etc/passwd", false, false},
		{"idp.example.com", false, false},
		{"", false, false},
	} {
		for allowLocalProviders, isValid := range map[bool]bool{
			true:  test.isValidLocally,
			false: test.isValidInSaaS,
		} {
			err := NewOIDCClient(allowLocalProviders).ValidateIssuer(test.issuer)
			if isValid && err != nil || !isValid && !errors.Is(err, ErrInvalidIssuer) {
				t.Errorf("issuer %q, local providers %t: got %v", test.issuer, allowLocalProviders, err)
			}
		}
	}
}
