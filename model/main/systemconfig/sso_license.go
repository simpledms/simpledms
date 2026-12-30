package systemconfig

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"time"
)

const ssoLicensePublicKey = "ArFmgPVHzZELw3UTs6y4AwFMZGVLFmiPKlSN/CRICqA="

// The signature covers the feature, public origin and last valid UTC date.
func validSSOLicense(origin, license string, now time.Time) bool {
	until, encoded, ok := strings.Cut(license, ".")
	if !ok || origin == "" {
		return false
	}
	lastDay, err := time.Parse(time.DateOnly, until)
	if err != nil || !now.Before(lastDay.AddDate(0, 0, 1)) {
		return false
	}
	signature, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return false
	}
	key, err := base64.StdEncoding.DecodeString(ssoLicensePublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return false
	}
	message := "simpledms-sso-v1\n" + strings.TrimSuffix(origin, "/") + "\n" + until
	return ed25519.Verify(key, []byte(message), signature)
}
