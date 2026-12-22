package sso

import "strings"

type idTokenClaims struct {
	Email string `json:"email"`
	// Providers send booleans, strings or numbers.
	EmailVerified any `json:"email_verified"`
	// Entra ID's optional claim for the same purpose.
	EmailDomainOwnerVerified any    `json:"xms_edov"`
	GivenName                string `json:"given_name"`
	FamilyName               string `json:"family_name"`
	Name                     string `json:"name"`
	HostedDomain             string `json:"hd"`
}

// isIncomplete reports whether the user info may know more about the user.
func (qq *idTokenClaims) isIncomplete() bool {
	return qq.Email == "" ||
		!qq.reportsEmailVerification() ||
		(qq.GivenName == "" && qq.FamilyName == "" && qq.Name == "")
}

func (qq *idTokenClaims) reportsEmailVerification() bool {
	return qq.EmailVerified != nil || qq.EmailDomainOwnerVerified != nil
}

// names splits the display name if the provider does not send its parts.
func (qq *idTokenClaims) names() (string, string) {
	firstName := strings.TrimSpace(qq.GivenName)
	lastName := strings.TrimSpace(qq.FamilyName)
	if firstName != "" || lastName != "" {
		return firstName, lastName
	}
	name := strings.TrimSpace(qq.Name)
	index := strings.LastIndex(name, " ")
	if index < 0 {
		return name, ""
	}
	return strings.TrimSpace(name[:index]), name[index+1:]
}

func (qq *idTokenClaims) isEmailUnverified() bool {
	return isExplicitlyFalse(qq.EmailVerified) || isExplicitlyFalse(qq.EmailDomainOwnerVerified)
}

func isExplicitlyFalse(claim any) bool {
	switch value := claim.(type) {
	case nil:
		return false
	case bool:
		return !value
	case string:
		return !strings.EqualFold(value, "true") && value != "1"
	case float64:
		return value != 1
	default:
		return true
	}
}
