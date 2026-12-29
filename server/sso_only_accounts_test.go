package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
)

// The account page hides these actions. A password or passkey that somebody sets up with a direct
// request would start to work once the organization stops using SSO.
func TestUsersOfSSOCannotSetUpPasswordsAndPasskeys(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	organization.test()
	member := organization.invite("user@example.com", tenantrole.User)
	accountx := harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText("user@example.com"))).
		OnlyX(t.Context())
	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(accountx.ID).
		SetCredentialID([]byte("old passkey")).
		SetCredentialJSON([]byte("{}")).
		SetName("Old passkey").
		ExecX(t.Context())
	accountPage := member.post(harness.actions.Dashboard.AccountCardsPartial.Endpoint(), "/", nil)
	requireSSOStatus(t, accountPage, http.StatusOK)
	for _, label := range []string{"Set password", "Change password", "Register passkey", "Regenerate backup codes"} {
		if strings.Contains(accountPage.Body.String(), label) {
			t.Errorf("the account page offers %q", label)
		}
	}
	authActions := harness.actions.Auth
	passwords := url.Values{
		"CurrentOrTemporaryPassword": {"supersecret"},
		"NewPassword":                {"new-password-123"},
		"ConfirmPassword":            {"new-password-123"},
	}

	for _, tc := range []struct {
		name     string
		endpoint string
		form     url.Values
	}{
		{
			name:     "set the first password",
			endpoint: authActions.SetInitialPasswordCmd.Endpoint(),
			form:     passwords,
		},
		{
			name:     "change the password",
			endpoint: authActions.ChangePasswordCmd.Endpoint(),
			form:     passwords,
		},
		{
			name:     "register a passkey",
			endpoint: authActions.PasskeyRegisterBeginCmd.Endpoint(),
		},
		{
			name:     "create backup codes for an old passkey",
			endpoint: authActions.RegeneratePasskeyCodesCmd.Endpoint(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.endpoint == authActions.ChangePasswordCmd.Endpoint() {
				setAccountPasswordForTest(t, harness, accountx.ID, "supersecret")
			}
			requireSSOStatus(t, member.post(tc.endpoint, "/", tc.form), http.StatusForbidden)
		})
	}

	// Owners need a passkey in case the provider fails.
	device := newPasskeyTestDevice(t, harness)
	device.ssoTestBrowser = organization.browser
	requireSSOStatus(t, device.requestRegistration(identityTestPassword), http.StatusOK)
}
