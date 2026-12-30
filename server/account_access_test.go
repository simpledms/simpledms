package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"entgo.io/ent/dialect/sql"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/mail"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// The page after the action is in this language too.
func TestMessagesUseTheLanguageOfTheAccount(t *testing.T) {
	h := newActionTestHarness(t)
	accountx, _ := signUpAccount(t, h, "german@example.com")
	setAccountPasswordForTest(t, h, accountx.ID, identityTestPassword)
	h.mainDB.ReadWriteConn.Account.Update().SetLanguage(language.German).ExecX(t.Context())
	browser := newSSOTestBrowser(t, h)

	signIn := browser.post(h.actions.Auth.SignInCmd.Endpoint(), "/", url.Values{
		"Email": {"german@example.com"}, "Password": {identityTestPassword},
	})
	assertContains(t, signIn.Body.String(), "Angemeldet.")

	update := browser.post(h.actions.Auth.EditAccountCmd.Endpoint(), route.Account(), url.Values{
		"AccountID": {accountx.PublicID.String()}, "Language": {language.French.String()},
	})
	assertContains(t, update.Body.String(), "Compte mis à jour.")
}

func TestSignInWorksIfTheSessionOfTheBrowserWasRevoked(t *testing.T) {
	h := newActionTestHarness(t)
	accountx, _ := signUpAccount(t, h, "user@example.com")
	setAccountPasswordForTest(t, h, accountx.ID, identityTestPassword)
	browser := newSSOTestBrowser(t, h)
	browser.cookies[cookiex.SessionCookieName()] = "revoked"

	signIn := browser.post(h.actions.Auth.SignInCmd.Endpoint(), "/", url.Values{
		"Email": {"user@example.com"}, "Password": {identityTestPassword},
	})
	requireSSOStatus(t, signIn, http.StatusOK)
	if got := signIn.Header().Get("HX-Redirect"); got != route.Dashboard() {
		t.Errorf("HX-Redirect = %q, want the dashboard: %s", got, signIn.Body)
	}
	if cookie := browser.cookies[cookiex.SessionCookieName()]; cookie == "" || cookie == "revoked" {
		t.Errorf("session cookie = %q, want a new one", cookie)
	}
}

// The temporary password would not work as long as the account has a passkey.
func TestResetOfAccountWithPasskeyMailsNoPassword(t *testing.T) {
	h := newPasskeyTestHarness(t)
	enableMailsForTest(t, h)
	accountx, _ := signUpAccount(t, h, "passkey@example.com")
	storedPasskeyTestDevice(t, h, accountx.ID)
	hash := h.mainDB.ReadWriteConn.Account.GetX(t.Context(), accountx.ID).TemporaryPasswordHash

	response := newSSOTestBrowser(t, h).post(
		h.actions.Auth.ResetPasswordCmd.Endpoint(), "/", url.Values{"Email": {"passkey@example.com"}},
	)
	requireSSOStatus(t, response, http.StatusOK)

	accountx = h.mainDB.ReadWriteConn.Account.GetX(t.Context(), accountx.ID)
	if accountx.TemporaryPasswordHash != hash {
		t.Error("the account got a new temporary password")
	}
	resetMail := h.mainDB.ReadWriteConn.Mail.Query().
		Where(mail.ReceiverID(accountx.ID)).
		Order(mail.ByID(sql.OrderDesc())).
		FirstX(t.Context())
	assertContains(t, resetMail.Body, "Sign in with your passkey or a backup code.")
	if strings.Contains(resetMail.Body, "Your temporary password is") {
		t.Error("the mail has a password")
	}
}

func TestPasskeysCanBeToldApart(t *testing.T) {
	h := newPasskeyTestHarness(t)
	accountx, _ := signUpAccount(t, h, "passkey@example.com")
	// the first of two passkeys was deleted
	other := createUnusablePasskeyForTest(t, h, accountx.ID)
	other.Update().SetName("Passkey 2").ExecX(t.Context())
	device := registeredPasskeyTestDevice(t, h, accountx.ID)

	names := h.mainDB.ReadWriteConn.PasskeyCredential.Query().Select("name").StringsX(t.Context())
	if strings.Join(names, ", ") != "Passkey 2, Passkey 3" {
		t.Errorf("names = %q, want different ones", names)
	}

	dialog := device.post(h.actions.Auth.DeletePasskeyCmd.FormEndpoint(), route.Account(), url.Values{
		"PasskeyID": {other.PublicID.String()}, "PasskeyName": {"Passkey 2"},
	})
	assertContains(t, dialog.Body.String(), "Delete the passkey «Passkey 2»?")

	rename := device.post(h.actions.Auth.RenamePasskeyCmd.Endpoint(), route.Account(), url.Values{
		"PasskeyID": {other.PublicID.String()}, "Name": {strings.Repeat("L", 101)},
	})
	requireSSOStatus(t, rename, http.StatusBadRequest)

	register := device.post(h.actions.Auth.PasskeyRegisterDialog.Endpoint(), route.Account(), nil)
	assertContains(t, register.Body.String(), "Your current backup codes stop working.")
}

func TestAccountPageOffersThePasswordOnlyIfItCanBeUsed(t *testing.T) {
	h := newPasskeyTestHarness(t)
	h.router.RegisterPage(route.AccountRoute(), h.actions.Dashboard.AccountPage.Handler)
	accountx, _ := signUpAccount(t, h, "passkey@example.com")
	browser := newSSOTestBrowser(t, h)
	browser.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
		t, h, accountx.ID,
	)
	const setPassword = "No password set"

	assertContains(t, browser.get(route.Account()).Body.String(), setPassword)
	storedPasskeyTestDevice(t, h, accountx.ID)
	if strings.Contains(browser.get(route.Account()).Body.String(), setPassword) {
		t.Error("the account page offers a password that cannot be used")
	}
	if err := withMainContext(t, h, h.mainDB.ReadWriteConn.Account.GetX(t.Context(), accountx.ID), func(
		_ *entmain.Tx, mainCtx *ctxx.MainContext,
	) error {
		if tasks := h.actions.Dashboard.DashboardCardsPartial.OpenTaskCards(mainCtx); len(tasks) != 0 {
			t.Errorf("open task %q although the password cannot be used", tasks[0].Headline.Text.String(mainCtx))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestUsersAreSortedLikeInAnAddressBook(t *testing.T) {
	h := newActionTestHarness(t)
	accountx, tenantx := signUpAccount(t, h, "owner@example.com")
	db := initTenantDB(t, h, tenantx)
	if err := withTenantContext(t, h, accountx, tenantx, db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		for number, name := range []string{"Zeller", "Ärmel", "blanc"} {
			tc.TTx.User.Create().SetAccountID(int64(1000 + number)).SetRole(tenantrole.User).
				SetEmail(entx.NewCIText(name + "@example.com")).SetFirstName("Kim").SetLastName(name).ExecX(tc)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	browser := newSSOTestBrowser(t, h)
	browser.cookies[cookiex.SessionCookieName()] = createSessionForAccountForRulesTest(
		t, h, accountx.ID,
	)

	list := browser.post(
		h.actions.ManageTenantUsers.UserListPartial.Endpoint(),
		route.ManageUsersOfTenant(tenantx.PublicID.String()), nil,
	).Body.String()
	last := 0
	for _, name := range []string{"Kim Ärmel", "Kim blanc", "Test User", "Kim Zeller"} {
		position := strings.Index(list, name)
		if position <= last {
			t.Errorf("%q is missing or in the wrong place", name)
		}
		last = position
	}
}
