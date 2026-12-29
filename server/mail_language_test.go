package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/mail"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// The language of an email is the one its recipient chose, not the one of the request.
func TestAccountMailsUseLanguageOfRecipient(t *testing.T) {
	post := func(
		t *testing.T, h *actionTestHarness, session, endpoint, page string, form url.Values,
	) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Current-URL", page)
		req.Header.Set("Accept-Language", "en")
		if session != "" {
			req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
		}
		rr := httptest.NewRecorder()
		h.router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
		}
	}
	assertMail := func(t *testing.T, h *actionTestHarness, email, subject, text string) {
		t.Helper()
		ctx := context.Background()
		recipient := h.mainDB.ReadWriteConn.Account.Query().
			Where(account.Email(entx.NewCIText(email))).OnlyX(ctx)
		mailx := h.mainDB.ReadWriteConn.Mail.Query().Where(mail.ReceiverID(recipient.ID)).OnlyX(ctx)
		if mailx.Subject != subject || !strings.Contains(mailx.Body, text) {
			t.Fatalf("got mail %q: %s", mailx.Subject, mailx.Body)
		}
	}

	t.Run("password reset", func(t *testing.T) {
		h := newActionTestHarness(t)
		enableMailsForTest(t, h)
		createAccount(t, h.mainDB, "german@example.com", "supersecret")
		h.mainDB.ReadWriteConn.Account.Update().
			SetLanguage(language.German).ExecX(context.Background())
		post(t, h, "", h.actions.Auth.ResetPasswordCmd.Endpoint(), "/", url.Values{
			"Email": {"german@example.com"},
		})
		assertMail(t, h, "german@example.com", "SimpleDMS Passwort zurücksetzen", "Passwort")
	})

	t.Run("invitation", func(t *testing.T) {
		h := newActionTestHarness(t)
		owner, tenantx := signUpAccount(t, h, "inviting-owner@example.com")
		initTenantDB(t, h, tenantx)
		setAccountPasswordForTest(t, h, owner.ID, identityTestPassword)
		tenantID := tenantx.PublicID.String()
		post(
			t, h, createSessionForAccountForRulesTest(t, h, owner.ID),
			h.actions.ManageTenantUsers.CreateUserCmd.Endpoint(),
			route.ManageUsersOfTenant(tenantID),
			confirmedForm(url.Values{
				"Role": {"User"}, "Email": {"invited@example.com"},
				"FirstName": {"Invited"}, "LastName": {"User"}, "Language": {"German"},
			}),
		)
		assertMail(t, h, "invited@example.com", "Willkommen bei SimpleDMS", "eingeladen.")
	})
}
