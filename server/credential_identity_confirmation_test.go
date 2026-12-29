package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	mainprivacy "github.com/simpledms/simpledms/db/entmain/privacy"
)

// A credential keeps working after the session ends. With a stolen session, somebody could create
// one and read the documents until the owner of the account revokes it.
func TestSessionAloneCreatesNoCredentials(t *testing.T) {
	h := newActionTestHarness(t)
	f := newMCPFixtureWithWrites(t, h, "identity-confirmation")
	dashboard := h.actions.Dashboard
	values := url.Values{
		"Label":            {"New client"},
		"Destination":      {f.tenant.PublicID.String() + ":" + f.spaceID},
		"CanUploadToInbox": {"true"},
	}
	allowCtx := mainprivacy.DecisionContext(t.Context(), mainprivacy.Allow)
	countCredentials := func() int {
		return h.mainDB.ReadOnlyConn.MCPCredential.Query().CountX(allowCtx) +
			h.mainDB.ReadOnlyConn.WebDAVCredential.Query().CountX(allowCtx)
	}
	for _, tc := range []struct {
		name, form, endpoint string
	}{
		{
			name:     "MCP",
			form:     dashboard.CreateMCPCredentialCmd.FormEndpoint(),
			endpoint: dashboard.CreateMCPCredentialCmd.Endpoint(),
		},
		{
			name:     "WebDAV",
			form:     dashboard.CreateWebDAVCredentialCmd.FormEndpoint(),
			endpoint: dashboard.CreateWebDAVCredentialCmd.Endpoint(),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			existing := countCredentials()
			form := f.browser(tc.form, nil)
			if form.Code != http.StatusOK ||
				!strings.Contains(form.Body.String(), `name="IdentityConfirmation"`) ||
				!strings.Contains(form.Body.String(), `autocomplete="current-password"`) {
				t.Errorf("the form does not ask for the password: %d %s", form.Code, form.Body.String())
			}
			requireRefusal(t, f.browser(tc.endpoint, values), passwordMissing)
			if got := countCredentials(); got != existing {
				t.Fatalf("a session alone created %d credentials", got-existing)
			}
			requireSSOStatus(t, f.browser(tc.endpoint, confirmedForm(values)), http.StatusOK)
			if got := countCredentials(); got != existing+1 {
				t.Errorf("created %d credentials, want 1", got-existing)
			}
		})
	}
}
