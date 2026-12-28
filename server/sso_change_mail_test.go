package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/entmain/mail"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
)

// Whoever controls the connection decides who can sign in. An owner must notice a change made by
// somebody else, also if it was made with their own session.
func TestOwnersAreMailedAboutEveryChangeOfTheSSOConnection(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	secondOwner := organization.addUser("second@example.com", tenantrole.Owner)
	harness.mainDB.ReadWriteConn.Account.UpdateOneID(secondOwner.ID).
		SetLanguage(language.German).
		ExecX(context.Background())
	user := organization.addUser("user@example.com", tenantrole.User)
	mailsTo := func(accountx *entmain.Account) []*entmain.Mail {
		return harness.mainDB.ReadWriteConn.Mail.Query().
			Where(mail.HasReceiverWith(account.ID(accountx.ID))).
			Order(mail.ByID()).
			AllX(context.Background())
	}
	sentCount := len(mailsTo(organization.owner))
	secondSentCount := len(mailsTo(secondOwner))
	userSentCount := len(mailsTo(user))

	requireMails := func(change, wantText, wantGermanText string) {
		t.Helper()
		sentCount++
		secondSentCount++
		mails, secondMails := mailsTo(organization.owner), mailsTo(secondOwner)
		if len(mails) != sentCount || len(secondMails) != secondSentCount {
			t.Fatalf("%s: expected one mail for each owner, got %d of %d and %d of %d",
				change, len(mails), sentCount, len(secondMails), secondSentCount)
		}
		for body, want := range map[string]string{
			mails[sentCount-1].Body:             wantText,
			secondMails[secondSentCount-1].Body: wantGermanText,
		} {
			for _, part := range []string{
				want, "owner@example.com", ssoTestOrigin + route.OrganizationSettings(organization.id),
			} {
				if !strings.Contains(body, part) {
					t.Errorf("%s: %q is missing in %q", change, part, body)
				}
			}
		}
		if len(mailsTo(user)) != userSentCount {
			t.Errorf("%s: only owners should get a mail", change)
		}
	}

	organization.connect()
	requireMails("save", organization.provider.issuer(), organization.provider.issuer())

	organization.test()
	organization.enableOwnerPasskey()
	requireSSOStatus(t, organization.require("true"), http.StatusOK)
	requireMails("require", "now required", "jetzt vorgeschrieben")
	requireSSOStatus(t, organization.require("false"), http.StatusOK)
	requireMails("stop requiring", "now optional", "jetzt freiwillig")
	requireSSOStatus(t, organization.command(
		harness.actions.Dashboard.DeleteSSOConnectionCmd.Endpoint(), nil,
	), http.StatusOK)
	requireMails("remove", "removed", "entfernt")

	requireSSOStatus(t, organization.save("http://insecure.example.com", "id", "secret"), http.StatusBadRequest)
	if len(mailsTo(organization.owner)) != sentCount {
		t.Error("a rejected change must not send a mail")
	}
}

// An owner can have an account that belongs to another organization.
func TestOwnersFromOtherOrganizationsAreMailedAboutSSOChanges(t *testing.T) {
	harness := newSSOTestHarness(t)
	organization := newSSOTestOrganization(t, harness, "owner@example.com")
	externalOwner, _ := signUpAccount(t, harness, "external@example.com")
	assignAccountToTenant(
		t, harness.mainDB, organization.tenant.ID, externalOwner.ID, tenantrole.Owner, false,
	)
	mailCount := func() int {
		return harness.mainDB.ReadWriteConn.Mail.Query().
			Where(mail.HasReceiverWith(account.ID(externalOwner.ID))).
			CountX(context.Background())
	}
	countBefore := mailCount()

	organization.connect()

	if got := mailCount() - countBefore; got != 1 {
		t.Fatalf("expected one mail for the external owner, got %d", got)
	}
}
