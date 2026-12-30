package license

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// Issued for a reserved example origin by bin/issue-license.sh.
const datedBusinessKey = "eyJ2ZXJzaW9uIjoxLCJlZGl0aW9uIjoiYnVzaW5lc3MiLCJvcmlnaW4iOiJodHRwczovL2xpY2Vuc2UuZXhhbXBsZS5vcmc6ODQ0MyIsImV4cGlyZXMiOiIyMDMxLTAxLTAxIn0=.aFhtYUb7KbIYrFdqG0qUoTHi+yuXH2uJyDNZVhvGdRukxmCjb9qRE/aDsuiQQHpKWbEx6UxBWAmVRNYBC3QkDg=="

func TestBusinessLicenseBindsOriginAndLastUTCDate(t *testing.T) {
	const origin = "https://license.example.org:8443"
	midnight := time.Date(2031, 1, 2, 0, 0, 0, 0, time.UTC)
	before := midnight.Add(-time.Nanosecond)
	encoded, signature, _ := strings.Cut(datedBusinessKey, ".")
	message, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	perpetual := strings.Replace(string(message), `,"expires":"2031-01-01"`, "", 1)
	for _, tc := range []struct {
		name, origin, key string
		now               time.Time
		want              bool
	}{
		{"last instant", origin, datedBusinessKey, before, true},
		{"trailing slash", origin + "/", datedBusinessKey, before, true},
		{"expired", origin, datedBusinessKey, midnight, false},
		{"different port", "https://license.example.org", datedBusinessKey, before, false},
		{"different host", "https://other.example.org:8443", datedBusinessKey, before, false},
		{"removed expiry", origin, base64.StdEncoding.EncodeToString([]byte(perpetual)) + "." + signature, before, false},
		{"altered signature", origin, encoded + ".B" + signature[1:], before, false},
		{"malformed", origin, "!." + signature, before, false},
		{"missing signature", origin, encoded + ".", before, false},
		{"missing key", origin, "", before, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsBusiness(tc.origin, tc.key, tc.now); got != tc.want {
				t.Errorf("IsBusiness = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestBusinessPayloadOnlyOmittedExpiryIsPerpetual(t *testing.T) {
	const origin = "https://dms.example.com"
	const prefix = `{"version":1,"edition":"business","origin":"https://dms.example.com"`
	future := time.Date(2300, 1, 1, 0, 0, 0, 0, time.UTC)
	if !validBusinessPayload([]byte(prefix+"}"), origin, future) {
		t.Fatal("perpetual license expired")
	}
	for _, payload := range []string{
		prefix + `,"expires":""}`, prefix + `,"expires":null}`, prefix + `,"expires":false}`,
		prefix + `,"expires":"2300-02-29"}`, prefix + `,"expires":"2020-12-31"}`,
		strings.Replace(prefix, "business", "other", 1) + "}",
		strings.Replace(prefix, "1", "2", 1) + "}",
		prefix,
	} {
		if validBusinessPayload([]byte(payload), origin, future) {
			t.Errorf("accepted %s", payload)
		}
	}
}
