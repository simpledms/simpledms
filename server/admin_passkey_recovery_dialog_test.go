package server

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/util/cookiex"
)

func TestAdminsAndSupportersCreateBackupCodesForUsersInADialog(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	accounts := harness.mainDB.ReadWriteConn.Account
	target, _ := signUpAccount(t, harness, "locked-out@example.com")
	accounts.UpdateOneID(target.ID).SetFirstName("Grace").SetLastName("Hopper").ExecX(t.Context())
	harness.mainDB.ReadWriteConn.PasskeyCredential.Create().
		SetAccountID(target.ID).
		SetCredentialID([]byte(rand.Text())).
		SetCredentialJSON([]byte("{}")).
		SetName("Lost phone").
		ExecX(t.Context())
	dashboard, authActions := harness.actions.Dashboard, harness.actions.Auth
	command := authActions.AdminPasskeyRecoveryCmd

	for _, tc := range []struct {
		role  mainrole.MainRole
		cards string // the only page of the role that offers the dialog
	}{
		{role: mainrole.Admin, cards: dashboard.SystemCardsPartial.Endpoint()},
		{role: mainrole.Supporter, cards: dashboard.AccountCardsPartial.Endpoint()},
		{role: mainrole.User},
	} {
		t.Run(tc.role.String(), func(t *testing.T) {
			operator, _ := signUpAccount(t, harness, strings.ToLower(tc.role.String())+"@example.com")
			setAccountPasswordForTest(t, harness, operator.ID, identityTestPassword)
			accounts.UpdateOneID(operator.ID).SetRole(tc.role).ExecX(t.Context())
			browser := newSSOTestBrowser(t, harness)
			browser.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
				t, harness, operator.ID,
			)

			for _, cards := range []string{
				dashboard.SystemCardsPartial.Endpoint(), dashboard.AccountCardsPartial.Endpoint(),
			} {
				isOffered := strings.Contains(browser.post(cards, "/", nil).Body.String(), command.FormEndpoint())
				if isOffered != (cards == tc.cards) {
					t.Errorf("%s offers the dialog: %t", cards, isOffered)
				}
			}
			form := browser.post(command.FormEndpoint(), "/", nil)
			if tc.role == mainrole.User {
				requireSSOStatus(t, form, http.StatusForbidden)
				return
			}
			requireSSOStatus(t, form, http.StatusOK)
			for _, name := range []string{"Email", "IdentityConfirmation"} {
				if !strings.Contains(form.Body.String(), `name="`+name+`"`) {
					t.Errorf("the dialog does not ask for %s", name)
				}
			}

			rr := browser.post(command.Endpoint(), "/", confirmedForm(url.Values{
				"Email": {"locked-out@example.com"},
			}))
			requireSSOStatus(t, rr, http.StatusOK)
			var trigger struct {
				Generated struct{ RecoveryCodesToken string } `json:"passkeyRecoveryCodesGenerated"`
			}
			if err := json.Unmarshal([]byte(rr.Header().Get("HX-Trigger")), &trigger); err != nil {
				t.Fatalf("HX-Trigger %q: %v", rr.Header().Get("HX-Trigger"), err)
			}
			var created struct{ RecoveryCodes []string }
			if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
				t.Fatal(err)
			}
			codes := browser.post(authActions.PasskeyRecoveryCodesDialog.Endpoint(), "/", url.Values{
				"Token": {trigger.Generated.RecoveryCodesToken},
			})
			requireSSOStatus(t, codes, http.StatusOK)
			// The print and the download name the user, not the admin.
			for _, text := range append(created.RecoveryCodes, "Grace Hopper") {
				if !strings.Contains(codes.Body.String(), text) {
					t.Errorf("the dialog does not show %q", text)
				}
			}
		})
	}
}

// The command signs the target out, so admins would not see the codes for their own account.
func TestAdminsCannotReplaceTheirOwnBackupCodesInTheDialogForUsers(t *testing.T) {
	harness := newPasskeyTestHarness(t)
	admin, _ := signUpAccount(t, harness, "admin@example.com")
	device := registeredPasskeyTestDevice(t, harness, admin.ID)
	accounts := harness.mainDB.ReadWriteConn.Account
	accounts.UpdateOneID(admin.ID).SetRole(mainrole.Admin).ExecX(t.Context())
	existing := accounts.GetX(t.Context(), admin.ID).PasskeyRecoveryCodeHashes

	rr := device.post(
		harness.actions.Auth.AdminPasskeyRecoveryCmd.Endpoint(),
		"/",
		confirmedFormWith(url.Values{"Email": {"Admin@example.com"}}, device.identityConfirmation()),
	)

	requireSSOStatus(t, rr, http.StatusBadRequest)
	if !strings.Contains(rr.Body.String(), "Regenerate backup codes") {
		t.Errorf("the message does not say where to do it: %s", rr.Body.String())
	}
	if !slices.Equal(accounts.GetX(t.Context(), admin.ID).PasskeyRecoveryCodeHashes, existing) {
		t.Error("the backup codes were replaced")
	}
	if !initialPasswordSessionExists(harness, device.cookies[cookiex.SessionCookieName()]) {
		t.Error("the admin was signed out")
	}
}
