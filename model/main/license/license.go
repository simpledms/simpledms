// Package license verifies SimpleDMS licenses offline. The application decides
// which features belong to each edition.
package license

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

const publicKeyBase64 = "ArFmgPVHzZELw3UTs6y4AwFMZGVLFmiPKlSN/CRICqA="

// IsBusiness verifies a signed Business license for the configured public origin.
// Only an omitted expiry grants perpetual access.
func IsBusiness(origin, key string, now time.Time) bool {
	encoded, signature, ok := strings.Cut(strings.TrimSpace(key), ".")
	if !ok || origin == "" {
		return false
	}
	message, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || !validSignature(message, signature) {
		return false
	}
	return validBusinessPayload(message, origin, now)
}

func validBusinessPayload(message []byte, origin string, now time.Time) bool {
	var payload struct {
		Version int             `json:"version"`
		Edition string          `json:"edition"`
		Origin  string          `json:"origin"`
		Expires json.RawMessage `json:"expires"`
	}
	if err := json.Unmarshal(message, &payload); err != nil {
		return false
	}
	if payload.Version != 1 || payload.Edition != "business" || payload.Origin == "" || payload.Origin != strings.TrimSuffix(origin, "/") {
		return false
	}
	if payload.Expires == nil {
		return true
	}
	var until string
	return json.Unmarshal(payload.Expires, &until) == nil && validThrough(until, now)
}

// ValidLegacySSO accepts the original dated SSO keys only for SSO setup.
func ValidLegacySSO(origin, key string, now time.Time) bool {
	until, signature, ok := strings.Cut(strings.TrimSpace(key), ".")
	if !ok || origin == "" || !validThrough(until, now) {
		return false
	}
	message := "simpledms-sso-v1\n" + strings.TrimSuffix(origin, "/") + "\n" + until
	return validSignature([]byte(message), signature)
}

func validThrough(until string, now time.Time) bool {
	lastDay, err := time.Parse(time.DateOnly, until)
	return err == nil && now.Before(lastDay.AddDate(0, 0, 1))
}

func validSignature(message []byte, encoded string) bool {
	signature, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return false
	}
	key, err := base64.StdEncoding.DecodeString(publicKeyBase64)
	return err == nil && len(key) == ed25519.PublicKeySize && ed25519.Verify(key, message, signature)
}
