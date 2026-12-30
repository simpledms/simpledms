package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/action/auth"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/mail"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/privacy"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
)

// newSSOUserCreationTest returns an organization that creates users of example.com.
func newSSOUserCreationTest(t *testing.T) *ssoTestOrganization {
	t.Helper()
	organization := newSSOTestOrganization(t, newSSOTestHarness(t), "owner@example.com")
	organization.connect()
	organization.test()
	requireSSOStatus(t, organization.setUserCreation("example.com"), http.StatusOK)
	return organization
}

func (qq *ssoTestOrganization) setUserCreation(emailDomains string) *httptest.ResponseRecorder {
	qq.browser.t.Helper()
	return qq.command(
		qq.harness.actions.Dashboard.SetSSOUserCreationCmd.Endpoint(),
		url.Values{"EmailDomains": {emailDomains}},
	)
}

func (qq *ssoTestOrganization) accounts(email string) []*entmain.Account {
	return qq.harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText(email)), account.DeletedAtIsNil()).
		AllX(context.Background())
}

func (qq *ssoTestOrganization) users(email string) []*enttenant.User {
	qq.browser.t.Helper()
	tenantDB, _ := qq.harness.tenantDBs.Load(qq.tenant.ID)
	return tenantDB.ReadWriteConn.User.Query().
		Where(user.Email(entx.NewCIText(email))).
		AllX(context.Background())
}

func (qq *ssoTestOrganization) requireNoUser(email string) {
	qq.browser.t.Helper()
	if accounts, users := len(qq.accounts(email)), len(qq.users(email)); accounts != 0 || users != 0 {
		qq.browser.t.Fatalf("expected no user %q, got %d accounts and %d users", email, accounts, users)
	}
}

func TestSSOCreatesUserOnlyAfterSuccessfulSignIn(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	const email = "ada@example.com"
	claims := ssoClaims("ada-subject", email)
	claims["given_name"], claims["family_name"] = "Ada", "Lovelace"

	// Attempts that fail leave nothing behind.
	visitor := newSSOTestBrowser(t, organization.harness)
	requireSSOStatus(t, visitor.get(route.OrganizationSignInPage(organization.id)), http.StatusOK)
	providerPage, err := url.Parse(visitor.start(organization))
	if err != nil {
		t.Fatal(err)
	}
	organization.requireNoUser(email)
	state := url.QueryEscape(providerPage.Query().Get("state"))
	for _, result := range []string{"&error=access_denied", "&code=wrong"} {
		callback := route.SSOCallback(organization.id) + "?state=" + state + result
		requireSSONotice(t, visitor.get(callback).Header().Get("Location"), auth.SSONoticeFailed)
		organization.requireNoUser(email)
	}
	foreignCallback := organization.provider.authorize(visitor.start(organization), claims)
	requireSSONotice(
		t,
		newSSOTestBrowser(t, organization.harness).get(foreignCallback).Header().Get("Location"),
		auth.SSONoticeFailed,
	)
	organization.requireNoUser(email)

	requireSSODashboard(t, visitor.signIn(organization, claims))
	requireSSOSignedIn(t, visitor)
	requireSSODashboard(t, newSSOTestBrowser(t, organization.harness).signIn(organization, claims))
	accounts, users := organization.accounts(email), organization.users(email)
	if len(accounts) != 1 || len(users) != 1 {
		t.Fatalf("expected one user, got %d accounts and %d users", len(accounts), len(users))
	}
	if accountx := accounts[0]; accountx.FirstName != "Ada" || accountx.LastName != "Lovelace" ||
		accountx.PasswordHash != "" || accountx.TemporaryPasswordHash != "" {
		t.Fatalf("expected a named account without password, got %+v", accountx)
	}
	userx := users[0]
	if userx.AccountID != accounts[0].ID || userx.Role != tenantrole.User ||
		userx.QuerySpaces().CountX(privacy.DecisionContext(context.Background(), privacy.Allow)) != 0 {
		t.Fatalf("expected a normal user without Spaces, got %+v", userx)
	}
	mails := organization.harness.mainDB.ReadWriteConn.Mail.Query().
		Where(mail.HasReceiverWith(account.ID(organization.owner.ID)), mail.BodyContains(email)).
		AllX(context.Background())
	if len(mails) != 1 ||
		!strings.Contains(mails[0].Body, ssoTestOrigin+route.ManageUsersOfTenant(organization.id)) {
		t.Fatalf("expected one mail with a link to the users for the owner, got %d", len(mails))
	}
}

// Providers do not always send a first and a last name.
func TestOwnersCanEditUsersWithoutLastName(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	const email = "madonna@example.com"
	claims := ssoClaims("madonna-subject", email)
	claims["given_name"] = "Madonna"
	visitor := newSSOTestBrowser(t, organization.harness)
	requireSSODashboard(t, visitor.signIn(organization, claims))

	edit := organization.browser.post(
		organization.harness.actions.ManageTenantUsers.EditUserCmd.Endpoint(),
		route.ManageUsersOfTenant(organization.id),
		confirmedForm(url.Values{
			"UserID": {organization.users(email)[0].PublicID.String()},
			"Role":   {tenantrole.Owner.String()}, "FirstName": {"Madonna"}, "LastName": {""},
		}),
	)
	requireSSOStatus(t, edit, http.StatusOK)
	if userx := organization.users(email)[0]; userx.Role != tenantrole.Owner || userx.LastName != "" {
		t.Errorf("role = %s, last name = %q", userx.Role, userx.LastName)
	}
}

// The form for creating users limits names to 50 characters. A sign-in must not fail because of that.
func TestSSOShortensLongNamesOfNewUsers(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	const email = "long@example.com"
	claims := ssoClaims("long-subject", email)
	claims["given_name"], claims["family_name"] = strings.Repeat("ä", 51), strings.Repeat("ö", 50)

	requireSSODashboard(t, newSSOTestBrowser(t, organization.harness).signIn(organization, claims))

	users := organization.users(email)
	if len(users) != 1 {
		t.Fatalf("expected one user, got %d", len(users))
	}
	if userx := users[0]; userx.FirstName != strings.Repeat("ä", 50) ||
		userx.LastName != strings.Repeat("ö", 50) {
		t.Errorf("unexpected names: %q %q", userx.FirstName, userx.LastName)
	}
	// The limit of new users per day counts only those that an owner created.
	if users[0].CreatedBy != 0 {
		t.Errorf("user was created by %d, want nobody", users[0].CreatedBy)
	}
}

func TestSSODoesNotCreateOtherUsers(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	signIn := func(claims map[string]any) string {
		browser := newSSOTestBrowser(t, organization.harness)
		location := browser.signIn(organization, claims)
		browser.requireSignedOut()
		return location
	}

	requireSSONotice(t, signIn(ssoClaims("guest", "guest@other.com")), auth.SSONoticeNoAccount)
	organization.requireNoUser("guest@other.com")
	unverified := ssoClaims("unverified", "unverified@example.com")
	unverified["email_verified"] = false
	requireSSONotice(t, signIn(unverified), auth.SSONoticeEmailUnverified)
	organization.requireNoUser("unverified@example.com")
	requireSSONotice(t, signIn(map[string]any{"sub": "no-email"}), auth.SSONoticeNoAccount)

	// The account of another organization stays as it is.
	other, _ := signUpAccount(t, organization.harness, "taken@example.com")
	requireSSONotice(t, signIn(ssoClaims("taken", "taken@example.com")), auth.SSONoticeNoAccount)
	if accounts := organization.accounts("taken@example.com"); len(accounts) != 1 || accounts[0].ID != other.ID ||
		len(organization.users("taken@example.com")) != 0 {
		t.Fatal("expected the other organization's account to stay untouched")
	}

	requireSSOStatus(t, organization.setUserCreation(""), http.StatusOK)
	requireSSONotice(t, signIn(ssoClaims("late", "late@example.com")), auth.SSONoticeNoAccount)
	organization.requireNoUser("late@example.com")
}

// Only a visitor's sign-in creates users. An owner's test and the check of a session do not.
func TestSignedInUsersDoNotCreateUsersWithSSO(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	const email = "new@example.com"
	requireSSONotice(
		t,
		organization.browser.signIn(organization, ssoClaims("new", email)),
		auth.SSONoticeNoAccount,
	)
	organization.requireNoUser(email)

	browser := organization.invite("user@example.com", tenantrole.User)
	browser.setCheckDueSince(time.Second)
	callback := organization.provider.authorize(
		browser.startCheck(organization, route.Dashboard()),
		ssoClaims("new", email),
	)
	browser.get(callback)
	browser.requireSignedOut()
	organization.requireNoUser(email)
}

// Owners delete users who leave. They may still be active at the provider.
func TestSSODoesNotCreateDeletedUserAgain(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	const email = "user@example.com"
	claims := ssoClaims("user-subject", email)
	browser := newSSOTestBrowser(t, organization.harness)
	requireSSODashboard(t, browser.signIn(organization, claims))

	requireSSOStatus(t, organization.browser.post(
		organization.harness.actions.ManageTenantUsers.DeleteUserCmd.Endpoint(),
		route.ManageUsersOfTenant(organization.id),
		url.Values{"UserID": {organization.userID(email)}},
	), http.StatusOK)
	if location := browser.get(route.Dashboard()).Header().Get("Location"); location != "/" {
		t.Fatalf("expected the deleted user to be signed out, got %q", location)
	}
	requireSSONotice(
		t,
		newSSOTestBrowser(t, organization.harness).signIn(organization, claims),
		auth.SSONoticeNoAccount,
	)
	organization.requireNoUser(email)

	// The provider's user stays the same after a change of the email.
	const newEmail = "renamed@example.com"
	renamed := ssoClaims("user-subject", newEmail)
	requireSSONotice(
		t,
		newSSOTestBrowser(t, organization.harness).signIn(organization, renamed),
		auth.SSONoticeNoAccount,
	)
	organization.requireNoUser(newEmail)

	// An owner can still decide otherwise.
	organization.createUser(newEmail, tenantrole.User)
	for range 2 {
		requireSSODashboard(t, newSSOTestBrowser(t, organization.harness).signIn(organization, renamed))
	}
}

// A closed connection could otherwise leave an account that owners do not see among their users.
func TestSSOCreatesWholeUserIfTheVisitorLeaves(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	const email = "ada@example.com"
	organization.provider.userInfo = map[string]any{"sub": "ada"}
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	provider := organization.provider.server.Config.Handler
	organization.provider.server.Config.Handler = http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		provider.ServeHTTP(rw, req)
		if req.URL.Path == "/userinfo" {
			leave()
		}
	})
	claims := ssoClaims("ada", email)
	claims["email_verified"] = true

	browser := newSSOTestBrowser(t, organization.harness)
	callback := organization.provider.authorize(browser.start(organization), claims)
	req := httptest.NewRequest(http.MethodGet, strings.TrimPrefix(callback, ssoTestOrigin), nil)
	browser.do(req.WithContext(ctx))
	if ctx.Err() == nil {
		t.Fatal("expected the visitor to leave during the sign-in")
	}
	if accounts, users := len(organization.accounts(email)), len(organization.users(email)); accounts != 1 || users != 1 {
		t.Fatalf("expected a whole user, got %d accounts and %d users", accounts, users)
	}
}

// The organization's database may be half migrated then.
func TestSSODoesNotCreateUsersDuringMaintenance(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	const email = "ada@example.com"
	tenantUpdate := organization.harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(organization.tenant.ID)
	tenantUpdate.SetMaintenanceModeEnabledAt(time.Now()).ExecX(context.Background())
	browser := newSSOTestBrowser(t, organization.harness)
	requireSSONotice(t, browser.signIn(organization, ssoClaims("ada", email)), auth.SSONoticeFailed)
	browser.requireSignedOut()
	organization.requireNoUser(email)

	organization.harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(organization.tenant.ID).
		ClearMaintenanceModeEnabledAt().
		ExecX(context.Background())
	requireSSODashboard(t, browser.signIn(organization, ssoClaims("ada", email)))
}

// Owners write domains with umlauts, but many providers send the ASCII form.
func TestSSOFindsUsersWithEitherSpellingOfTheirEmailDomain(t *testing.T) {
	const email, providerEmail = "ada@müller.ch", "ada@xn--mller-kva.ch"
	organization := newSSOUserCreationTest(t)
	requireSSOStatus(t, organization.setUserCreation("müller.ch"), http.StatusOK)
	organization.createUser(email, tenantrole.User)
	claims := ssoClaims("ada", providerEmail)
	requireSSODashboard(t, newSSOTestBrowser(t, organization.harness).signIn(organization, claims))
	organization.requireNoUser(providerEmail)

	requireSSOStatus(t, organization.browser.post(
		organization.harness.actions.ManageTenantUsers.DeleteUserCmd.Endpoint(),
		route.ManageUsersOfTenant(organization.id),
		url.Values{"UserID": {organization.userID(email)}},
	), http.StatusOK)
	requireSSONotice(
		t,
		newSSOTestBrowser(t, organization.harness).signIn(organization, claims),
		auth.SSONoticeNoAccount,
	)
	organization.requireNoUser(providerEmail)
}

func TestSSOUserCreationUsesUserInfoAndBrowserLanguage(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	const email = "ada@example.com"
	organization.provider.userInfo = map[string]any{"sub": "ada-subject", "name": "Ada King Lovelace"}
	browser := newSSOTestBrowser(t, organization.harness)
	callback := organization.provider.authorize(browser.start(organization), ssoClaims("ada-subject", email))
	req := httptest.NewRequest(http.MethodGet, strings.TrimPrefix(callback, ssoTestOrigin), nil)
	req.Header.Set("Accept-Language", "de-CH,de;q=0.9")
	requireSSODashboard(t, browser.do(req).Header().Get("Location"))

	accountx := organization.accounts(email)[0]
	if accountx.FirstName != "Ada King" || accountx.LastName != "Lovelace" || accountx.Language != language.German {
		t.Fatalf("expected name and language, got %+v", accountx)
	}

	// Neither a missing name nor a language without translation keeps users out.
	organization.provider.userInfo = nil
	browser = newSSOTestBrowser(t, organization.harness)
	callback = organization.provider.authorize(
		browser.start(organization),
		ssoClaims("nameless", "nameless@example.com"),
	)
	req = httptest.NewRequest(http.MethodGet, strings.TrimPrefix(callback, ssoTestOrigin), nil)
	req.Header.Set("Accept-Language", "es")
	requireSSODashboard(t, browser.do(req).Header().Get("Location"))
	if got := organization.accounts("nameless@example.com")[0].Language; got != language.English {
		t.Fatalf("expected English for a language accounts cannot use, got %s", got)
	}
}

func TestOwnerSetsSSOUserCreation(t *testing.T) {
	organization := newSSOUserCreationTest(t)
	settings := func() string {
		return organization.browser.get(route.OrganizationSettings(organization.id)).Body.String()
	}
	for _, want := range []string{
		"Users with the email domain example.com",
		"Disabling a user at the identity provider does not delete them here.",
		"Owners, and users who can still use a password, keep access until you delete them.",
		ssoTestOrigin + route.OrganizationSignInPage(organization.id),
	} {
		if !strings.Contains(settings(), want) {
			t.Errorf("expected %q on the settings page", want)
		}
	}
	users := organization.harness.router
	users.RegisterPage(
		route.ManageUsersOfTenantRoute(),
		organization.harness.actions.ManageTenantUsers.ManageUsersOfTenantPage.Handler,
	)
	if page := organization.browser.get(route.ManageUsersOfTenant(organization.id)).Body.String(); !strings.Contains(
		page,
		"Disabling them at the identity provider is not enough.",
	) {
		t.Error("expected the reminder on the users page")
	}

	cmd := organization.harness.actions.Dashboard.SetSSOUserCreationCmd
	form := organization.browser.post(
		cmd.ModalLinkAttrs(cmd.Data(nil), "").HxPost,
		route.OrganizationSettings(organization.id),
		nil,
	).Body.String()
	if !strings.Contains(form, "Email domains") || strings.Contains(form, "(optional)") {
		t.Errorf("expected a required field for the email domains, got %s", form)
	}

	requireSSOStatus(t, organization.setUserCreation("not a domain"), http.StatusBadRequest)
	if domains := organization.connection().UserCreationDomains; len(domains) != 1 || domains[0] != "example.com" {
		t.Fatalf("expected a wrong entry to change nothing, got %q", domains)
	}
	member := organization.invite("user@example.com", tenantrole.User)
	requireSSOStatus(t, member.post(
		organization.harness.actions.Dashboard.SetSSOUserCreationCmd.Endpoint(),
		route.OrganizationSettings(organization.id),
		url.Values{"EmailDomains": {"other.com"}},
	), http.StatusForbidden)

	requireSSOStatus(t, organization.setUserCreation(""), http.StatusOK)
	if !strings.Contains(settings(), "Create users automatically") {
		t.Error("expected the settings page to offer the creation again")
	}
}
