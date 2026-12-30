package systemconfig

import (
	"strings"
	"testing"
	"time"
)

func TestSSOLicenseBindsOriginAndLastUTCDate(t *testing.T) {
	const origin = "https://license.example.org:8443"
	const license = "2031-01-01.abkm9Sz1fR3mD/oHwRlWq5hxodK+VoR7dDfXoDCi4bqGuPUIqwFp4EgB4R0hzV0jLiB9jYbA5WZgUZefvrS8AA=="
	midnight := time.Date(2031, 1, 2, 0, 0, 0, 0, time.UTC)
	before := midnight.Add(-time.Nanosecond)
	for _, tc := range []struct {
		name, origin, license string
		now                   time.Time
		want                  bool
	}{
		{"last instant", origin, license, before, true},
		{"trailing slash", origin + "/", license, before, true},
		{"expired", origin, license, midnight, false},
		{"different port", "https://license.example.org", license, before, false},
		{"different host", "https://other.example.org:8443", license, before, false},
		{"extended date", origin, strings.Replace(license, "2031", "2032", 1), before, false},
		{"altered signature", origin, strings.Replace(license, ".a", ".b", 1), before, false},
		{"invalid encoding", origin, "2031-01-01.!", before, false},
		{"missing signature", origin, "2031-01-01.", before, false},
		{"missing license", origin, "", before, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validSSOLicense(tc.origin, tc.license, tc.now); got != tc.want {
				t.Errorf("validSSOLicense = %t, want %t", got, tc.want)
			}
		})
	}
}
