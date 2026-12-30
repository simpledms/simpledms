package server

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/simpledms/simpledms/action/auth"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/accountutil"
	"github.com/simpledms/simpledms/util/cookiex"
)

const (
	identityTestPassword = "supersecret"

	passwordMissing   = "Please enter your password to continue."
	passwordWrong     = "The password is wrong."
	passkeyMissing    = "Please confirm with your passkey to continue."
	passkeyInvalid    = "Please try again with a passkey of the account you are signed in with."
	backupCodeInvalid = "The backup code is wrong or was already used."
	sessionTooOld     = "This action needs a sign-in within the last 15 minutes."
)

// identityTestPasswordHash is computed once, because hashing takes long on purpose and most tests need
// an account with a password.
var identityTestPasswordHash = sync.OnceValue(func() string {
	return accountutil.PasswordHash(identityTestPassword, "test-salt")
})

// confirmedForm is the form sent by a user who typed identityTestPassword.
func confirmedForm(form url.Values) url.Values {
	return confirmedFormWith(form, identityTestPassword)
}

func confirmedFormWith(form url.Values, proof string) url.Values {
	confirmed := url.Values{auth.IdentityConfirmationFieldName: {proof}}
	maps.Copy(confirmed, form)
	return confirmed
}

// sensitiveCommand is a command with which somebody with a stolen session could get lasting access
// or lock out the owner of the account.
type sensitiveCommand struct {
	name string
	send func(device *passkeyTestDevice, proof string) *httptest.ResponseRecorder
}

func sensitiveCommands(organization *ssoTestOrganization) []sensitiveCommand {
	actions := organization.harness.actions
	command := func(name, endpoint string, form url.Values) sensitiveCommand {
		return sensitiveCommand{name: name, send: func(
			device *passkeyTestDevice, proof string,
		) *httptest.ResponseRecorder {
			return device.post(
				endpoint, route.OrganizationSettings(organization.id), confirmedFormWith(form, proof),
			)
		}}
	}
	credential := url.Values{
		"Label":            {"New client"},
		"Destination":      {organization.id + ":space"},
		"CanUploadToInbox": {"true"},
	}
	return []sensitiveCommand{
		{name: "register a passkey", send: (*passkeyTestDevice).requestRegistration},
		command("regenerate backup codes", actions.Auth.RegeneratePasskeyCodesCmd.Endpoint(), nil),
		command("delete temporary password", actions.Auth.ClearTemporaryPasswordCmd.Endpoint(), nil),
		command("backup codes for another account", actions.Auth.AdminPasskeyRecoveryCmd.Endpoint(), url.Values{
			"Email": {"user@example.com"},
		}),
		command("set the first passphrase", actions.Admin.ChangePassphraseCmd.Endpoint(), url.Values{
			"NewPassphrase": {"application-passphrase"}, "ConfirmNewPassphrase": {"different"},
		}),
		command("create MCP credential", actions.Dashboard.CreateMCPCredentialCmd.Endpoint(), credential),
		command("create WebDAV credential", actions.Dashboard.CreateWebDAVCredentialCmd.Endpoint(), credential),
		command("save SSO connection", actions.Dashboard.SaveSSOConnectionCmd.Endpoint(), url.Values{
			"Issuer":       {organization.provider.issuer()},
			"ClientID":     {ssoTestClientID},
			"ClientSecret": {ssoTestClientSecret},
		}),
		command("require SSO", actions.Dashboard.ToggleSSORequirementCmd.Endpoint(), url.Values{
			"IsRequired": {"true"},
		}),
		command("create users with SSO", actions.Dashboard.SetSSOUserCreationCmd.Endpoint(), url.Values{
			"EmailDomains": {"example.com"},
		}),
		command(
			"enforce passkeys",
			actions.Dashboard.ToggleTenantPasskeyEnforcementCmd.Endpoint(),
			url.Values{"TenantID": {organization.id}, "EnforcePasskeys": {"false"}},
		),
		command("create a user", actions.ManageTenantUsers.CreateUserCmd.Endpoint(), url.Values{
			"Role": {"User"}, "Email": {"new-user@example.com"}, "FirstName": {"New"},
			"LastName": {"User"}, "Language": {"English"},
		}),
		command("create an owner", actions.ManageTenantUsers.CreateUserCmd.Endpoint(), url.Values{
			"Role": {"Owner"}, "Email": {"second-owner@example.com"}, "FirstName": {"New"},
			"LastName": {"Owner"}, "Language": {"English"},
		}),
		command("make a user an owner", actions.ManageTenantUsers.EditUserCmd.Endpoint(), url.Values{
			"UserID": {organization.userID("user@example.com")}, "Role": {"Owner"},
			"FirstName": {"New"}, "LastName": {"Owner"},
		}),
		command("reset SSO link", actions.ManageTenantUsers.ResetSSOLinkCmd.Endpoint(), url.Values{
			"UserID": {organization.userID("user@example.com")},
		}),
		command("remove SSO", actions.Dashboard.DeleteSSOConnectionCmd.Endpoint(), nil),
		command("delete all passkeys", actions.Auth.ClearPasskeysCmd.Endpoint(), nil),
	}
}

func newSensitiveCommandsOrganization(t *testing.T) *ssoTestOrganization {
	t.Helper()
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(organization.owner.ID).
		SetRole(mainrole.Admin).
		ExecX(t.Context())
	organization.connect()
	organization.createUser("user@example.com", tenantrole.User)
	return organization
}

func requireRefusal(t *testing.T, rr *httptest.ResponseRecorder, message string) {
	t.Helper()
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), message) {
		t.Errorf("status = %d, want 403 and %q: %s", rr.Code, message, rr.Body.String())
	}
}

func requireProofAccepted(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	for _, message := range []string{
		passwordMissing, passwordWrong, passkeyMissing, passkeyInvalid, backupCodeInvalid,
		sessionTooOld,
	} {
		if strings.Contains(rr.Body.String(), message) {
			t.Errorf("a valid proof was refused: %s", message)
		}
	}
	if rr.Code == http.StatusTooManyRequests || rr.Code >= http.StatusInternalServerError {
		t.Errorf("status = %d: %s", rr.Code, rr.Body.String())
	}
}

// Even right after signing in, a session alone is not enough, and a proof does not unlock the
// commands that follow.
func TestSensitiveCommandsNeedThePasswordEveryTime(t *testing.T) {
	organization := newSensitiveCommandsOrganization(t)
	device := newPasskeyTestDevice(t, organization.harness)
	commands := sensitiveCommands(organization)
	for index, command := range commands {
		t.Run(command.name, func(t *testing.T) {
			device.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
				t, organization.harness, organization.owner.ID,
			)
			requireRefusal(t, command.send(device, ""), passwordMissing)
			requireRefusal(t, command.send(device, "wrong"), passwordWrong)
			requireProofAccepted(t, command.send(device, identityTestPassword))
			next := commands[(index+1)%len(commands)]
			requireRefusal(t, next.send(device, ""), passwordMissing)
		})
	}
}

func TestSensitiveCommandsNeedThePasskeyEveryTime(t *testing.T) {
	organization := newSensitiveCommandsOrganization(t)
	device := registeredPasskeyTestDevice(t, organization.harness, organization.owner.ID)
	for _, command := range sensitiveCommands(organization) {
		t.Run(command.name, func(t *testing.T) {
			device.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
				t, organization.harness, organization.owner.ID,
			)
			requireRefusal(t, command.send(device, ""), passkeyMissing)
			if rr := command.send(device, identityTestPassword); rr.Code != http.StatusForbidden {
				t.Errorf("password: status = %d, want 403", rr.Code)
			}
			requireProofAccepted(t, command.send(device, device.identityConfirmation()))
		})
	}
}

func TestPasskeyConfirmsOnlyItsAccountAndOneRequest(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "passkey@example.com")
	otherAccount, _ := signUpAccount(t, harness, "other@example.com")
	device := registeredPasskeyTestDevice(t, harness, accountx.ID)
	otherDevice := registeredPasskeyTestDevice(t, harness, otherAccount.ID)
	regenerate := func(proof string) *httptest.ResponseRecorder {
		return device.post(
			harness.actions.Auth.RegeneratePasskeyCodesCmd.Endpoint(), "/", confirmedFormWith(nil, proof),
		)
	}

	requireRefusal(t, regenerate(otherDevice.identityConfirmation()), passkeyInvalid)
	otherSite := *device
	otherSite.origin = passkeyTestOrigin + ".phishing.example"
	requireRefusal(t, regenerate(otherSite.identityConfirmation()), passkeyInvalid)
	requireSSOStatus(t, regenerate("passkey:invalid"), http.StatusBadRequest)

	proof := device.identityConfirmation()
	requireSSOStatus(t, regenerate(proof), http.StatusOK)
	requireSSOStatus(t, regenerate(proof), http.StatusBadRequest)
}

// Whoever lost the passkey registers a new one with a backup code. Everything else has to wait.
func TestBackupCodeConfirmsOnlyANewPasskey(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "passkey@example.com")
	device := registeredPasskeyTestDevice(t, harness, accountx.ID)
	hash := func(code string) string { return accountutil.PasswordHash(code, "salt") }
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID).
		SetPasskeyRecoveryCodeSalt("salt").
		SetPasskeyRecoveryCodeHashes([]string{hash("ABCD2345"), hash("EFGH2345")}).
		ExecX(t.Context())
	authActions := harness.actions.Auth

	requireRefusal(t, device.post(
		authActions.RegeneratePasskeyCodesCmd.Endpoint(), "/", confirmedFormWith(nil, "ABCD-2345"),
	), passkeyMissing)
	regenerateForm := device.post(authActions.RegeneratePasskeyCodesCmd.FormEndpoint(), "/", nil)
	registerDialog := device.post(authActions.PasskeyRegisterDialog.Endpoint(), "/", nil)
	if strings.Contains(regenerateForm.Body.String(), "Use a backup code instead") {
		t.Error("the form for new backup codes offers a backup code")
	}
	if !strings.Contains(registerDialog.Body.String(), "Use a backup code instead") {
		t.Error("the dialog for a new passkey does not offer a backup code")
	}

	requireRefusal(t, device.requestRegistration("WRNG-2345"), backupCodeInvalid)
	newDevice := newPasskeyTestDevice(t, harness)
	newDevice.ssoTestBrowser = device.ssoTestBrowser
	cancelledCeremony := newDevice.beginRegistration("ABCD-2345")
	// The user cancelled the request of the browser and tries again with the same code.
	ceremony := newDevice.beginRegistration("ABCD-2345")
	requireSSOStatus(t, newDevice.finishRegistration(ceremony), http.StatusOK)

	// One code adds one passkey only, because the new passkey ends the other attempts.
	secondDevice := newPasskeyTestDevice(t, harness)
	secondDevice.ssoTestBrowser = device.ssoTestBrowser
	requireSSOStatus(t, secondDevice.finishRegistration(cancelledCeremony), http.StatusBadRequest)
	requireRefusal(t, newDevice.requestRegistration("ABCD-2345"), backupCodeInvalid)
}

// A request that fails later is rolled back. Its passkey response must not work again even so.
func TestPasskeyResponseOfAFailedRequestCannotBeReused(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "admin@example.com")
	device := registeredPasskeyTestDevice(t, harness, accountx.ID)
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID).SetRole(mainrole.Admin).ExecX(t.Context())
	authActions := harness.actions.Auth

	response := device.signInBody()
	proof := "passkey:" + string(response)
	failed := device.post(authActions.AdminPasskeyRecoveryCmd.Endpoint(), "/", confirmedFormWith(
		url.Values{"Email": {"nobody@example.com"}}, proof,
	))
	requireSSOStatus(t, failed, http.StatusBadRequest)
	if !strings.Contains(failed.Body.String(), "Account not found.") {
		t.Fatalf("the request did not fail after the confirmation: %s", failed.Body.String())
	}

	requireSSOStatus(t, device.post(
		authActions.RegeneratePasskeyCodesCmd.Endpoint(), "/", confirmedFormWith(nil, proof),
	), http.StatusBadRequest)
	requireSSOStatus(t, device.postJSON(
		authActions.PasskeySignInFinishCmd.Endpoint(), response,
	), http.StatusBadRequest)
}

func TestTemporaryPasswordConfirmsIdentity(t *testing.T) {
	const temporaryPassword = "temporary-password"
	for _, tc := range []struct {
		name                 string
		hasPassword          bool
		hasTemporaryPassword bool
		isExpired            bool
		wantLabel            string
		proof                string
		wantRefusal          string
	}{
		{name: "password", hasPassword: true, wantLabel: "Your password", proof: identityTestPassword},
		{
			name:                 "temporary password",
			hasTemporaryPassword: true,
			wantLabel:            "Your temporary password",
			proof:                temporaryPassword,
		},
		{
			name:                 "both",
			hasPassword:          true,
			hasTemporaryPassword: true,
			wantLabel:            "Your current or temporary password",
			proof:                temporaryPassword,
		},
		{
			name:                 "expired temporary password",
			hasTemporaryPassword: true,
			isExpired:            true,
			proof:                temporaryPassword,
			wantRefusal:          "Please set a password for your account first.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			harness := newPasskeyTestHarness(t)
			accountx, _ := signUpAccount(t, harness, "user@example.com")
			setAccountPasswordForTest(t, harness, accountx.ID, identityTestPassword)
			update := harness.mainDB.ReadWriteConn.Account.UpdateOneID(accountx.ID)
			if !tc.hasPassword {
				update.SetPasswordHash("").SetPasswordSalt("")
			}
			if tc.hasTemporaryPassword {
				expiresAt := time.Now().Add(time.Hour)
				if tc.isExpired {
					expiresAt = time.Now().Add(-time.Hour)
				}
				update.SetTemporaryPasswordSalt("salt").
					SetTemporaryPasswordHash(accountutil.PasswordHash(temporaryPassword, "salt")).
					SetTemporaryPasswordExpiresAt(expiresAt)
			}
			update.ExecX(t.Context())
			device := newPasskeyTestDevice(t, harness)
			device.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
				t, harness, accountx.ID,
			)

			dialog := device.post(harness.actions.Auth.PasskeyRegisterDialog.Endpoint(), "/", nil)
			if tc.wantRefusal != "" {
				requireRefusal(t, dialog, tc.wantRefusal)
				requireRefusal(t, device.requestRegistration(tc.proof), tc.wantRefusal)
				return
			}
			if !strings.Contains(dialog.Body.String(), tc.wantLabel) {
				t.Errorf("the dialog does not ask for %q: %s", tc.wantLabel, dialog.Body.String())
			}
			requireSSOStatus(t, device.requestRegistration(tc.proof), http.StatusOK)
		})
	}
}

// Whoever takes over a session must not find out the password with it.
func TestWrongPasswordsAreLimitedPerSession(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "user@example.com")
	setAccountPasswordForTest(t, harness, accountx.ID, identityTestPassword)
	device := newPasskeyTestDevice(t, harness)
	signIn := func() {
		device.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
			t, harness, accountx.ID,
		)
	}
	regenerate := func(proof string) *httptest.ResponseRecorder {
		return device.post(
			harness.actions.Auth.RegeneratePasskeyCodesCmd.Endpoint(), "/", confirmedFormWith(nil, proof),
		)
	}

	signIn()
	for range 11 {
		requireProofAccepted(t, regenerate(identityTestPassword))
	}
	for range 5 {
		requireRefusal(t, device.requestRegistration("wrong"), passwordWrong)
		requireRefusal(t, regenerate("wrong"), passwordWrong)
	}
	requireSSOStatus(t, regenerate(identityTestPassword), http.StatusTooManyRequests)
	signIn()
	requireProofAccepted(t, regenerate(identityTestPassword))
}

// Another owner could connect a provider and sign in as the first one with it.
func TestEditingUsersNeedsAProofOnlyToGrantOwnership(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.createUser("user@example.com", tenantrole.User)
	organization.createUser("second-owner@example.com", tenantrole.Owner)
	users := harness.actions.ManageTenantUsers
	post := func(endpoint string, form url.Values) *httptest.ResponseRecorder {
		return organization.browser.post(endpoint, route.ManageUsersOfTenant(organization.id), form)
	}
	edit := func(email string, role tenantrole.TenantRole) url.Values {
		return url.Values{
			"UserID": {organization.userID(email)}, "Role": {role.String()},
			"FirstName": {"Edited"}, "LastName": {"User"},
		}
	}

	for name, rr := range map[string]*httptest.ResponseRecorder{
		"edit a user":   post(users.EditUserCmd.Endpoint(), edit("user@example.com", tenantrole.User)),
		"edit an owner": post(users.EditUserCmd.Endpoint(), edit("second-owner@example.com", tenantrole.Owner)),
	} {
		if rr.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200: %s", name, rr.Code, rr.Body.String())
		}
	}

	const ownerCondition = `data-needed-if-field="Role" data-needed-if-value="Owner"`
	for name, tc := range map[string]struct {
		rr        *httptest.ResponseRecorder
		asksOwner bool
	}{
		"edit a user": {
			rr:        post(users.EditUserCmd.FormEndpoint(), edit("user@example.com", tenantrole.User)),
			asksOwner: true,
		},
		"edit an owner": {
			rr: post(users.EditUserCmd.FormEndpoint(), edit("second-owner@example.com", tenantrole.Owner)),
		},
	} {
		requireSSOStatus(t, tc.rr, http.StatusOK)
		if got := strings.Contains(tc.rr.Body.String(), ownerCondition); got != tc.asksOwner {
			t.Errorf("%s: the form asks for a proof for owners: %t: %s", name, got, tc.rr.Body.String())
		}
	}

	requireRefusal(t, post(
		users.EditUserCmd.Endpoint(), edit("user@example.com", tenantrole.Owner),
	), passwordMissing)
	requireSSOStatus(t, post(
		users.EditUserCmd.Endpoint(), confirmedForm(edit("user@example.com", tenantrole.Owner)),
	), http.StatusOK)

	// Older SSO sessions can still edit users.
	organization.browser.cookies[cookiex.SessionCookieName()] = createSessionForTest(
		t, harness, organization.owner.ID, time.Now().Add(-time.Hour), true,
	)
	requireSSOStatus(t, post(
		users.EditUserCmd.FormEndpoint(), edit("user@example.com", tenantrole.User),
	), http.StatusOK)
}

// "Turn off" only takes access away.
func TestTurningOffUserCreationNeedsNoProof(t *testing.T) {
	organization := newSensitiveCommandsOrganization(t)
	rr := organization.browser.post(
		organization.harness.actions.Dashboard.SetSSOUserCreationCmd.Endpoint(),
		route.OrganizationSettings(organization.id),
		url.Values{"EmailDomains": {""}},
	)
	requireSSOStatus(t, rr, http.StatusOK)
}

func TestConfirmationDialogsRefuseVisitors(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	authActions := harness.actions.Auth
	for _, endpoint := range []string{
		authActions.DeletePasskeyCmd.FormEndpoint(),
		authActions.RegeneratePasskeyCodesCmd.FormEndpoint(),
		authActions.ClearTemporaryPasswordCmd.FormEndpoint(),
		authActions.SetInitialPasswordCmd.FormEndpoint(),
		authActions.AdminPasskeyRecoveryCmd.FormEndpoint(),
		harness.actions.Dashboard.CreateMCPCredentialCmd.FormEndpoint(),
		harness.actions.Dashboard.CreateWebDAVCredentialCmd.FormEndpoint(),
		harness.actions.Admin.ChangePassphraseCmd.FormEndpoint(),
		harness.actions.ManageTenantUsers.CreateUserCmd.FormEndpoint(),
		harness.actions.ManageTenantUsers.EditUserCmd.FormEndpoint(),
	} {
		rr := newSSOTestBrowser(t, harness).post(endpoint, "/", url.Values{"Role": {"User"}})
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401: %s", endpoint, rr.Code, rr.Body.String())
		}
	}
}

// The values of a dialog that replaces a browser confirmation must reach its command.
func TestConfirmationDialogsSubmitTheirValues(t *testing.T) {
	organization := newSensitiveCommandsOrganization(t)
	actions := organization.harness.actions
	for _, tc := range []struct {
		endpoint string
		form     url.Values
		wantText string
	}{
		{
			endpoint: actions.Dashboard.ToggleSSORequirementCmd.FormEndpoint(),
			form:     url.Values{"IsRequired": {"true"}},
			wantText: "Require SSO for this organization?",
		},
		{
			endpoint: actions.Dashboard.ToggleSSORequirementCmd.FormEndpoint(),
			form:     url.Values{"IsRequired": {"false"}},
			wantText: "Make SSO optional for this organization?",
		},
		{
			endpoint: actions.Dashboard.DeleteSSOConnectionCmd.FormEndpoint(),
			wantText: "Remove the SSO connection of this organization?",
		},
		{
			endpoint: actions.ManageTenantUsers.ResetSSOLinkCmd.FormEndpoint(),
			form:     url.Values{"UserID": {organization.userID("user@example.com")}},
			wantText: "Reset the SSO link of this user?",
		},
		{
			endpoint: actions.Auth.DeletePasskeyCmd.FormEndpoint(),
			form:     url.Values{"PasskeyID": {"passkey-id"}, "PasskeyName": {"Laptop"}},
			wantText: "Delete the passkey «Laptop»?",
		},
	} {
		rr := organization.browser.post(
			tc.endpoint+"?wrapper=dialog", route.OrganizationSettings(organization.id), tc.form,
		)
		requireSSOStatus(t, rr, http.StatusOK)
		body := strings.Join(strings.Fields(rr.Body.String()), " ")
		if !strings.Contains(body, tc.wantText) {
			t.Errorf("%s does not explain %q", tc.endpoint, tc.wantText)
		}
		for name, values := range tc.form {
			if !strings.Contains(body, `<input value="`+values[0]+`" hidden name="`+name+`" type="hidden"`) {
				t.Errorf("%s does not submit %s=%s: %s", tc.endpoint, name, values[0], body)
			}
		}
	}
}

// Passkeys are registered with JSON, so the confirmation is part of its body.
func TestPasskeyRegistrationRejectsInvalidJSON(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, harness, "user@example.com")
	device := newPasskeyTestDevice(t, harness)
	device.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
		t, harness, accountx.ID,
	)
	body, err := json.Marshal([]string{"unexpected"})
	if err != nil {
		t.Fatal(err)
	}
	requireSSOStatus(t, device.postJSON(
		harness.actions.Auth.PasskeyRegisterBeginCmd.Endpoint(), body,
	), http.StatusBadRequest)
}
