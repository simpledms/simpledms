package server

import (
	"crypto/rand"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// A provider signs in all accounts of the organization. With the stolen session of an owner,
// somebody could connect their own one, sign in as the owner and register a passkey.
func TestSavingAnSSOConnectionNeedsARecentSignIn(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.connect()
	connection := organization.connection()

	organization.browser.cookies[cookiex.SessionCookieName()] = createSessionSignedInAt(
		t, harness, organization.owner.ID, time.Now().Add(-time.Hour),
	)
	form := organization.command(harness.actions.Dashboard.SaveSSOConnectionCmd.FormEndpoint(), nil)
	if form.Code != http.StatusForbidden {
		t.Errorf("form: status = %d, want %d", form.Code, http.StatusForbidden)
	}
	saved := organization.save(newSSOTestProvider(t).issuer(), ssoTestClientID, ssoTestClientSecret)
	if saved.Code != http.StatusForbidden {
		t.Errorf("save: status = %d, want %d", saved.Code, http.StatusForbidden)
	}
	for _, endpoint := range []string{harness.actions.Dashboard.ToggleSSORequirementCmd.Endpoint(), harness.actions.Dashboard.SetSSOUserCreationCmd.Endpoint(), harness.actions.ManageTenantUsers.ResetSSOLinkCmd.Endpoint(), harness.actions.Dashboard.DeleteSSOConnectionCmd.Endpoint()} {
		if got := organization.command(endpoint, nil).Code; got != http.StatusForbidden {
			t.Errorf("%s returned %d", endpoint, got)
		}
	}
	if got := organization.connection().Issuer; got != connection.Issuer {
		t.Errorf("an old session changed the provider to %s", got)
	}
}

// Another owner could connect a provider and sign in as the first one with it.
func TestGrantingOwnershipNeedsARecentSignIn(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	organization.createUser("user@example.com", tenantrole.User)
	organization.createUser("second-owner@example.com", tenantrole.Owner)
	users := harness.actions.ManageTenantUsers
	create := func(email string, role tenantrole.TenantRole) int {
		return organization.browser.post(
			users.CreateUserCmd.Endpoint(),
			route.ManageUsersOfTenant(organization.id),
			url.Values{
				"Role": {role.String()}, "Email": {email}, "FirstName": {"New"}, "LastName": {"User"},
				"Language": {"English"},
			},
		).Code
	}
	edit := func(email string, role tenantrole.TenantRole) int {
		return organization.browser.post(
			users.EditUserCmd.Endpoint(),
			route.ManageUsersOfTenant(organization.id),
			url.Values{
				"UserID": {organization.userID(email)}, "Role": {role.String()},
				"FirstName": {"Edited"}, "LastName": {"User"},
			},
		).Code
	}

	recentSession := organization.browser.cookies[cookiex.SessionCookieName()]
	organization.browser.cookies[cookiex.SessionCookieName()] = createSessionSignedInAt(
		t, harness, organization.owner.ID, time.Now().Add(-time.Hour),
	)
	for name, got := range map[string]int{
		"create an owner":      create("third-owner@example.com", tenantrole.Owner),
		"make a user an owner": edit("user@example.com", tenantrole.Owner),
	} {
		if got != http.StatusForbidden {
			t.Errorf("old session: %s: status = %d, want %d", name, got, http.StatusForbidden)
		}
	}
	for name, got := range map[string]int{
		"create a user": create("second-user@example.com", tenantrole.User),
		"edit a user":   edit("user@example.com", tenantrole.User),
		"edit an owner": edit("second-owner@example.com", tenantrole.Owner),
	} {
		if got != http.StatusOK {
			t.Errorf("old session: %s: status = %d, want %d", name, got, http.StatusOK)
		}
	}

	organization.browser.cookies[cookiex.SessionCookieName()] = recentSession
	if got := edit("user@example.com", tenantrole.Owner); got != http.StatusOK {
		t.Errorf("recent session: status = %d, want %d", got, http.StatusOK)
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
