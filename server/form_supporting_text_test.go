package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/simpledms/simpledms/util/cookiex"
)

// Rules that the server checks only after submitting must be stated in the form.
func TestFormsStateInputRules(t *testing.T) {
	h := newActionTestHarness(t)
	accountx, _ := signUpAccount(t, h, "input-rules@example.com")
	session := createSessionForAccountForRulesTest(t, h, accountx.ID)

	for _, tt := range []struct {
		name     string
		endpoint string
		want     string
	}{
		{
			"change password", h.actions.Auth.ChangePasswordCmd.FormEndpoint(),
			"At least 12 characters",
		},
		{
			"set password", h.actions.Auth.SetInitialPasswordCmd.FormEndpoint(),
			"At least 12 characters",
		},
		{
			"create users automatically", h.actions.Dashboard.SetSSOUserCreationCmd.FormEndpoint(),
			"Separate multiple domains with commas",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.endpoint, nil)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
			rr := httptest.NewRecorder()
			h.router.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
			}
			assertContains(t, rr.Body.String(), tt.want)
		})
	}
}
