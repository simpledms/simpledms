package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/session"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/accountutil"
	"github.com/simpledms/simpledms/util/cookiex"
)

// Neither the answers nor the limits of the sign-in form may tell which email addresses have an
// account. Anybody can give an existing account a temporary password with the reset form.
func TestSignInCmdAnswersUnknownAccountsLikeExistingOnes(t *testing.T) {
	harness := newActionTestHarness(t)
	randomID := regexp.MustCompile("[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}")
	signIn := func(email string) string {
		rr := postVisitorForm(harness, harness.actions.Auth.SignInCmd.Endpoint(), url.Values{
			"Email":    {email},
			"Password": {"wrong-password"},
		})
		return fmt.Sprintf("%d %s", rr.Code, randomID.ReplaceAllString(rr.Body.String(), "ID"))
	}

	for name, temporaryPasswordExpiresAt := range map[string]time.Time{
		"no-temporary-password":      {},
		"temporary-password":         time.Now().Add(time.Hour),
		"expired-temporary-password": time.Now().Add(-time.Hour),
	} {
		t.Run(name, func(t *testing.T) {
			email := name + "@example.com"
			createAccount(t, harness.mainDB, email, "supersecret")
			if !temporaryPasswordExpiresAt.IsZero() {
				updateAccountByEmail(harness, email).
					SetTemporaryPasswordSalt("salt").
					SetTemporaryPasswordHash("hash").
					SetTemporaryPasswordExpiresAt(temporaryPasswordExpiresAt).
					ExecX(context.Background())
			}

			for attempt := range 2 {
				existing, unknown := signIn(email), signIn("unknown-"+email)
				if existing != unknown {
					t.Fatalf(
						"attempt %d: existing account got %q, unknown account got %q",
						attempt+1, existing, unknown,
					)
				}
			}
		})
	}
}

// The form accepts some characters around an address that are not part of it.
func TestFormattedEmailsMeanTheSameAccount(t *testing.T) {
	const email = "formatted@example.com"
	noBreakSpace := string(rune(160))
	formattedEmail := noBreakSpace + "Formatted@Example.com" + noBreakSpace

	t.Run("sign-in attempts are counted together", func(t *testing.T) {
		harness := newActionTestHarness(t)
		createAccount(t, harness.mainDB, email, "supersecret")
		for _, address := range []string{email, "unknown-" + email} {
			for i, form := range []string{address, noBreakSpace + address} {
				rr := postVisitorForm(harness, harness.actions.Auth.SignInCmd.Endpoint(), url.Values{
					"Email":    {form},
					"Password": {"wrong-password"},
				})
				if want := []int{http.StatusOK, http.StatusUnauthorized}[i]; rr.Code != want {
					t.Errorf("attempt %d with %q: status %d, want %d", i+1, form, rr.Code, want)
				}
			}
		}
	})

	t.Run("reset password", func(t *testing.T) {
		harness := newActionTestHarness(t)
		enableMailsForTest(t, harness)
		createAccount(t, harness.mainDB, email, "supersecret")
		postVisitorForm(harness, harness.actions.Auth.ResetPasswordCmd.Endpoint(), url.Values{
			"Email": {formattedEmail},
		})
		if count := harness.mainDB.ReadOnlyConn.Mail.Query().CountX(t.Context()); count != 1 {
			t.Errorf("%d mails with a temporary password, want 1", count)
		}
	})

	t.Run("sign in with SSO", func(t *testing.T) {
		harness := newSSOTestHarness(t)
		organization := newSSOTestOrganization(t, harness, "owner@example.com")
		organization.connect()
		organization.test()
		organization.invite(email, tenantrole.User)
		requireSSOStatus(t, newSSOTestBrowser(t, harness).post(
			harness.actions.Auth.SSOSignInCmd.Endpoint(), "/", url.Values{"Email": {formattedEmail}},
		), http.StatusOK)
	})

	t.Run("sign in with a backup code", func(t *testing.T) {
		harness := newActionTestHarness(t)
		accountx, _ := signUpAccount(t, harness, email)
		salt, ok := accountutil.RandomSalt()
		if !ok {
			t.Fatal("no salt")
		}
		updateAccountByEmail(harness, email).
			SetPasskeyLoginEnabled(true).
			SetPasskeyRecoveryCodeSalt(salt).
			SetPasskeyRecoveryCodeHashes([]string{accountutil.PasswordHash("CODE2345", salt)}).
			ExecX(t.Context())
		postVisitorForm(harness, harness.actions.Auth.PasskeyRecoverySignInCmd.Endpoint(), url.Values{
			"Email":      {formattedEmail},
			"BackupCode": {"CODE-2345"},
		})
		if !harness.mainDB.ReadOnlyConn.Session.Query().Where(session.AccountID(accountx.ID)).ExistX(t.Context()) {
			t.Error("not signed in")
		}
	})
}

// The forms for signing in remove the spaces, so an address stored with them would never be found.
func TestNewAccountsAreStoredWithoutSpacesAroundTheEmail(t *testing.T) {
	harness := newActionTestHarness(t)
	noBreakSpace := string(rune(160))
	owner, tenantx := signUpAccount(t, harness, noBreakSpace+"owner@example.com")
	if email := owner.Email.String(); email != "owner@example.com" {
		t.Errorf("signed up as %q", email)
	}

	initTenantDB(t, harness, tenantx)
	setAccountPasswordForTest(t, harness, owner.ID, identityTestPassword)
	browser := newSSOTestBrowser(t, harness)
	browser.cookies[cookiex.SessionCookieName()] = createSessionSignedInAt(t, harness, owner.ID, time.Now())
	requireSSOStatus(t, browser.post(
		harness.actions.ManageTenantUsers.CreateUserCmd.Endpoint(),
		route.ManageUsersOfTenant(tenantx.PublicID.String()),
		confirmedForm(url.Values{
			"Role": {"User"}, "Email": {noBreakSpace + "invited@example.com"},
			"FirstName": {"Invited"}, "LastName": {"User"}, "Language": {"English"},
		}),
	), http.StatusOK)
	if !harness.mainDB.ReadWriteConn.Account.Query().
		Where(account.Email(entx.NewCIText("invited@example.com"))).
		ExistX(t.Context()) {
		t.Error("the invited user cannot be found by the email address")
	}
}

// The limits in memory start over when the server restarts.
func TestSignInCooldownSurvivesARestart(t *testing.T) {
	harness := newActionTestHarness(t)
	createAccount(t, harness.mainDB, "restart@example.com", "supersecret")
	signIn := func() int {
		return postVisitorForm(harness, harness.actions.Auth.SignInCmd.Endpoint(), url.Values{
			"Email":    {"restart@example.com"},
			"Password": {"supersecret"},
		}).Code
	}
	updateAccountByEmail(harness, "restart@example.com").
		SetLastLoginAttemptAt(time.Now()).
		ExecX(t.Context())
	if status := signIn(); status != http.StatusUnauthorized {
		t.Fatalf("status %d during the cooldown, want %d", status, http.StatusUnauthorized)
	}
}

// Hashing takes much longer than the rest of a request, so skipping it for unknown accounts
// would tell which email addresses have an account.
func TestSignInFormsTakeAsLongForUnknownAccounts(t *testing.T) {
	harness := newActionTestHarness(t)
	enableMailsForTest(t, harness)
	const attempts = 3
	for i := range attempts {
		createAccount(t, harness.mainDB, fmt.Sprintf("password-%d@example.com", i), "supersecret")
		temporaryPasswordEmail := fmt.Sprintf("temporary-password-%d@example.com", i)
		createAccount(t, harness.mainDB, temporaryPasswordEmail, "supersecret")
		updateAccountByEmail(harness, temporaryPasswordEmail).
			SetTemporaryPasswordSalt("salt").
			SetTemporaryPasswordHash("hash").
			SetTemporaryPasswordExpiresAt(time.Now().Add(time.Hour)).
			ExecX(context.Background())
		passkeyEmail := fmt.Sprintf("passkey-%d@example.com", i)
		createAccount(t, harness.mainDB, passkeyEmail, "supersecret")
		updateAccountByEmail(harness, passkeyEmail).
			SetPasskeyLoginEnabled(true).
			SetPasskeyRecoveryCodeSalt("salt").
			SetPasskeyRecoveryCodeHashes([]string{"hash"}).
			ExecX(context.Background())
	}
	measure := func(endpoint, email string) time.Duration {
		startedAt := time.Now()
		postVisitorForm(harness, endpoint, url.Values{
			"Email":      {email},
			"Password":   {"wrong-password"},
			"BackupCode": {"WRNG-0000"},
		})
		return time.Since(startedAt)
	}

	for _, tc := range []struct {
		name          string
		endpoint      string
		existingEmail string
		otherEmail    string
	}{
		{
			name:          "password sign-in",
			endpoint:      harness.actions.Auth.SignInCmd.Endpoint(),
			existingEmail: "password-%d@example.com",
			otherEmail:    "unknown-%d@example.com",
		},
		{
			name:          "sign-in with a temporary password",
			endpoint:      harness.actions.Auth.SignInCmd.Endpoint(),
			existingEmail: "temporary-password-%d@example.com",
			otherEmail:    "another-unknown-%d@example.com",
		},
		{
			name:          "password reset",
			endpoint:      harness.actions.Auth.ResetPasswordCmd.Endpoint(),
			existingEmail: "password-%d@example.com",
			otherEmail:    "unknown-%d@example.com",
		},
		{
			name:          "backup code of unknown account",
			endpoint:      harness.actions.Auth.PasskeyRecoverySignInCmd.Endpoint(),
			existingEmail: "passkey-%d@example.com",
			otherEmail:    "unknown-%d@example.com",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Taking turns exposes both to the same load. The fastest attempt has the least noise.
			existing, other := time.Hour, time.Hour
			for i := range attempts {
				existing = min(existing, measure(tc.endpoint, fmt.Sprintf(tc.existingEmail, i)))
				other = min(other, measure(tc.endpoint, fmt.Sprintf(tc.otherEmail, i)))
			}
			// One hash instead of two halves the time.
			if other < existing*2/3 {
				t.Fatalf("existing account took %s, the other one only %s", existing, other)
			}
		})
	}
}

func updateAccountByEmail(harness *actionTestHarness, email string) *entmain.AccountUpdate {
	return harness.mainDB.ReadWriteConn.Account.Update().
		Where(account.Email(entx.NewCIText(email)))
}

func postVisitorForm(
	harness *actionTestHarness,
	endpoint string,
	form url.Values,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	harness.router.ServeHTTP(rr, req)
	return rr
}
