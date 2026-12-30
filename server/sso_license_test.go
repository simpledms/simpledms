package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/ui/uix/route"
)

// Signed for the reserved test origin https://dms.example.com only.
const ssoTestLicense = "2099-12-31.tBIvR6ijmy0HtLmC3xwsBABeV9yszYDZK17ce4TZSeqnLx6zlHpVLgX5KFGAOLppJIsBf/FwGvTgUCUJghUSBQ=="

func TestSSOLicenseRequiredForSelfHostedSetup(t *testing.T) {
	harness := newSSOTestHarness(t)
	org := newSSOTestOrganization(t, harness, "owner@example.com")
	settings := func() string {
		rr := org.browser.get(route.OrganizationSettings(org.id))
		requireSSOStatus(t, rr, http.StatusOK)
		return rr.Body.String()
	}
	for _, key := range []string{"", "invalid"} {
		t.Setenv("SIMPLEDMS_SSO_LICENSE", key)
		if body := settings(); strings.Contains(body, "Set up SSO") || !strings.Contains(body, "SIMPLEDMS_SSO_LICENSE") {
			t.Fatal("expected license instructions instead of setup")
		}
		requireSSOStatus(t, org.save(org.provider.issuer(), ssoTestClientID, ssoTestClientSecret), http.StatusForbidden)
		if harness.mainDB.ReadWriteConn.SSOConnection.Query().ExistX(t.Context()) {
			t.Fatal("created an unlicensed connection")
		}
	}
	t.Setenv("SIMPLEDMS_SSO_LICENSE", ssoTestLicense)
	if !strings.Contains(settings(), "Set up SSO") {
		t.Fatal("licensed setup unavailable")
	}
	org.connect()
}

func TestSSOLicenseLossPreservesRequiredSignInAndSecretRotation(t *testing.T) {
	harness := newSSOTestHarness(t)
	org := newSSOTestOrganization(t, harness, "owner@example.com")
	org.addUser("user@example.com", tenantrole.User)
	org.connect()
	org.test()
	org.enableOwnerPasskey()
	requireSSOStatus(t, org.require("true"), http.StatusOK)
	t.Setenv("SIMPLEDMS_SSO_LICENSE", "")
	requireSSOStatus(t, org.save("https://other.example.com", ssoTestClientID, "new-secret"), http.StatusForbidden)
	requireSSOStatus(t, org.save(org.provider.issuer(), "other-client", "new-secret"), http.StatusForbidden)
	requireSSODashboard(t, newSSOTestBrowser(t, harness).signIn(org, ssoClaims("user", "user@example.com")))
	requireSSOStatus(t, org.save(org.provider.issuer(), ssoTestClientID, "new-secret"), http.StatusOK)
	if connection := org.connection(); !connection.IsRequired || connection.VerifiedAt == nil {
		t.Fatal("license loss changed the SSO requirement or verification")
	}
}
