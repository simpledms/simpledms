package server

import (
	"crypto/rand"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// Sessions of an identity provider have no password or passkey to confirm with.
func TestSensitiveCommandsNeedARecentSSOSignIn(t *testing.T) {
	organization := newSensitiveCommandsOrganization(t)
	device := newPasskeyTestDevice(t, organization.harness)
	signInAt := func(signedInAt time.Time) {
		device.cookies[cookiex.SessionCookieName()] = createSessionForTest(
			t, organization.harness, organization.owner.ID, signedInAt, true,
		)
	}
	for _, command := range sensitiveCommands(organization) {
		t.Run(command.name, func(t *testing.T) {
			signInAt(time.Now().Add(-16 * time.Minute))
			// With SSO, nobody can set up another sign-in method, whatever the age of the session.
			if rr := command.send(device, identityTestPassword); rr.Code != http.StatusForbidden {
				t.Errorf("old session: status = %d, want 403: %s", rr.Code, rr.Body.String())
			}
			signInAt(time.Now().Add(-14 * time.Minute))
			requireProofAccepted(t, command.send(device, ""))
		})
	}

	signInAt(time.Now().Add(-16 * time.Minute))
	form := organization.harness.actions.ManageTenantUsers.CreateUserCmd.FormEndpoint()
	usersURL := route.ManageUsersOfTenant(organization.id)
	requireRefusal(t, device.post(form, usersURL, nil), sessionTooOld)
	signInAt(time.Now().Add(-14 * time.Minute))
	rr := device.post(form, usersURL, nil)
	requireSSOStatus(t, rr, http.StatusOK)
	if strings.Contains(rr.Body.String(), "simpledms-identity-confirmation") {
		t.Error("the form asks an SSO user for a password or passkey")
	}
}

// The requirement does not apply to admins and supporters of the hosted service.
func TestSupportersCanUsePasswordsAndPasskeysIfSSOIsRequired(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", ssoTestOrigin)
	harness := newActionTestHarnessWithSaaS(t, true)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	requireSSOStatus(t, organization.save(
		"https://provider.example.com", ssoTestClientID, ssoTestClientSecret,
	), http.StatusOK)
	organization.connection().Update().
		SetVerifiedAt(time.Now()).
		SetIsRequired(true).
		ExecX(t.Context())
	supporter := organization.addUser("supporter@example.com", tenantrole.User)
	supporter.Update().
		SetRole(mainrole.Supporter).
		SetPasskeyLoginEnabled(true).
		ExecX(t.Context())
	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(supporter.ID).
		SetCredentialID([]byte(rand.Text())).
		SetCredentialJSON([]byte("{}")).
		SetName("Passkey").
		ExecX(t.Context())
	browser := newSSOTestBrowser(t, harness)
	browser.cookies[cookiex.SessionCookieName()] = createSessionSignedInAt(
		t, harness, supporter.ID, time.Now(),
	)

	requireOffered := func(endpoint string, labels ...string) {
		t.Helper()
		page := browser.post(endpoint, "/", nil)
		requireSSOStatus(t, page, http.StatusOK)
		for _, label := range labels {
			if !strings.Contains(page.Body.String(), label) {
				t.Errorf("%s does not offer %q", endpoint, label)
			}
		}
	}
	dashboard := harness.actions.Dashboard
	requireOffered(
		dashboard.AccountCardsPartial.Endpoint(), "Regenerate backup codes", "Register passkey",
	)

	harness.mainDB.ReadWriteConn.PasskeyCredential.Delete().ExecX(t.Context())
	supporter.Update().
		SetPasskeyLoginEnabled(false).
		SetPasswordHash("").
		SetPasswordSalt("").
		ExecX(t.Context())
	requireOffered(dashboard.DashboardCardsPartial.Endpoint(), "Set password now")
	setAccountPasswordForTest(t, harness, supporter.ID, "supersecret")
	requireOffered(dashboard.AccountCardsPartial.Endpoint(), "Change password")
}
