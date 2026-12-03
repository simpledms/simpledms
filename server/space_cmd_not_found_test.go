package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// Deleting or editing a Space that doesn't exist is a missing resource, not a server error.
func TestSpaceCmdsReportUnknownSpaceAsNotFound(t *testing.T) {
	harness := newActionTestHarness(t)
	ownerAccount, tenantx := signUpAccount(t, harness, "space-cmd-not-found@example.com")
	initTenantDB(t, harness, tenantx)
	session := createSessionForAccountForRulesTest(t, harness, ownerAccount.ID)
	organizationPage := route.SpacesRoot(tenantx.PublicID.String())
	spacesActions := harness.actions.Spaces

	for _, tc := range []struct {
		name     string
		endpoint string
		form     url.Values
	}{
		{name: "delete", endpoint: spacesActions.DeleteSpaceCmd.Endpoint(),
			form: url.Values{"SpaceID": {"unknown-space"}}},
		{name: "edit", endpoint: spacesActions.EditSpaceCmd.Endpoint(),
			form: url.Values{"SpaceID": {"unknown-space"}, "Name": {"Renamed"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.endpoint, strings.NewReader(tc.form.Encode()))
			req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			req.Header.Set("HX-Current-URL", "https://localhost"+organizationPage)
			rr := httptest.NewRecorder()
			harness.router.ServeHTTP(rr, req)
			if rr.Code != http.StatusNotFound {
				t.Fatalf("status %d, want %d: %s", rr.Code, http.StatusNotFound, rr.Body.String())
			}
			if !strings.Contains(rr.Body.String(), "Space not found.") {
				t.Fatalf("response misses the message: %s", rr.Body.String())
			}
		})
	}
}
