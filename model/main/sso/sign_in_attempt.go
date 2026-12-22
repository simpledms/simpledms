package sso

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"log"

	"golang.org/x/oauth2"
)

// SignInAttempt holds the secrets of one sign-in between the redirect to the provider and its
// callback. It is stored in a cookie of the browser that started the sign-in.
type SignInAttempt struct {
	// OrganizationID is compared with the callback path, so that a provider cannot pass its
	// sign-in on to the provider of another organization.
	OrganizationID string `json:"org"`
	State          string `json:"state"`
	Nonce          string `json:"nonce"`
	PKCEVerifier   string `json:"verifier"`
	// ReturnPath is the page to continue with, or empty for the default.
	ReturnPath string `json:"return,omitempty"`
}

func NewSignInAttempt(organizationID, returnPath string) *SignInAttempt {
	// GenerateVerifier returns 32 random bytes, which suits all three values.
	return &SignInAttempt{
		OrganizationID: organizationID,
		State:          oauth2.GenerateVerifier(),
		Nonce:          oauth2.GenerateVerifier(),
		PKCEVerifier:   oauth2.GenerateVerifier(),
		ReturnPath:     returnPath,
	}
}

func ParseSignInAttempt(encoded string) (*SignInAttempt, error) {
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	attempt := new(SignInAttempt)
	if err := json.Unmarshal(data, attempt); err != nil {
		return nil, err
	}
	// The cookie is not signed, so somebody could have planted it.
	attempt.ReturnPath = LocalPath(attempt.ReturnPath)
	return attempt, nil
}

func (qq *SignInAttempt) Encode() (string, error) {
	data, err := json.Marshal(qq)
	if err != nil {
		log.Println(err)
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

// Matches reports whether a callback belongs to this attempt.
func (qq *SignInAttempt) Matches(organizationID, state string) bool {
	if qq.OrganizationID == "" || qq.State == "" || qq.Nonce == "" || qq.PKCEVerifier == "" {
		return false
	}
	return qq.OrganizationID == organizationID &&
		subtle.ConstantTimeCompare([]byte(qq.State), []byte(state)) == 1
}
