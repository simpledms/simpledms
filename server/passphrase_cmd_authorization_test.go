package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// The passphrase commands tell signed-out and non-admin callers which action they were denied.

type passphraseCmdCase struct {
	name               string
	handler            func(httpx.ResponseWriter, *httpx.Request, ctxx.Context) error
	endpoint           string
	wantSignedOutText  string
	wantNonAdminText   string
	nonAdminFormFields url.Values
}

func passphraseCmdCases(h *actionTestHarness) []passphraseCmdCase {
	return []passphraseCmdCase{
		{
			name:              "change",
			handler:           h.actions.Admin.ChangePassphraseCmd.Handler,
			endpoint:          h.actions.Admin.ChangePassphraseCmd.Endpoint(),
			wantSignedOutText: "You must be signed in to change the passphrase.",
			wantNonAdminText:  "You must be an admin to change the passphrase.",
			nonAdminFormFields: url.Values{
				"NewPassphrase":        {"application-passphrase"},
				"ConfirmNewPassphrase": {"application-passphrase"},
			},
		},
		{
			// the form tells whether a passphrase is set
			name:              "change form",
			handler:           h.actions.Admin.ChangePassphraseCmd.FormHandler,
			endpoint:          h.actions.Admin.ChangePassphraseCmd.FormEndpoint(),
			wantSignedOutText: "You must be signed in to change the passphrase.",
			wantNonAdminText:  "You must be an admin to change the passphrase.",
		},
		{
			name:              "remove",
			handler:           h.actions.Admin.RemovePassphraseCmd.Handler,
			endpoint:          h.actions.Admin.RemovePassphraseCmd.Endpoint(),
			wantSignedOutText: "You must be signed in to remove the passphrase.",
			wantNonAdminText:  "You must be an admin to remove the passphrase.",
			nonAdminFormFields: url.Values{
				"CurrentPassphrase": {"application-passphrase"},
			},
		},
	}
}

func TestPassphraseCmdsTellNonAdminWhichActionIsDenied(t *testing.T) {
	h := newActionTestHarness(t)
	const (
		email    = "passphrase-user@example.com"
		password = "supersecret"
	)
	createAccountWithRole(t, h.mainDB, email, password, mainrole.User)
	sessionCookie := signInAndGetSessionCookie(t, h, email, password)

	for _, tc := range passphraseCmdCases(h) {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(
				http.MethodPost,
				tc.endpoint,
				strings.NewReader(tc.nonAdminFormFields.Encode()),
			)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			req.AddCookie(sessionCookie)
			rr := httptest.NewRecorder()

			h.router.ServeHTTP(rr, req)

			assertErrorSnackbar(t, rr, http.StatusForbidden, tc.wantNonAdminText)
		})
	}
}

// The router redirects signed-out visitors before admin commands run, so the commands' own
// check is exercised by calling them with a visitor context.
func TestPassphraseCmdsTellSignedOutVisitorWhichActionIsDenied(t *testing.T) {
	h := newActionTestHarness(t)

	for _, tc := range passphraseCmdCases(h) {
		t.Run(tc.name, func(t *testing.T) {
			mainTx, err := h.mainDB.ReadWriteConn.Tx(context.Background())
			if err != nil {
				t.Fatalf("start main tx: %v", err)
			}
			defer func() {
				_ = mainTx.Rollback()
			}()
			visitorCtx := ctxx.NewVisitorContext(
				context.Background(),
				mainTx,
				h.i18n,
				"",
				"",
				true,
				false,
				h.infra.SystemConfig().CommercialLicenseEnabled(),
			)
			req := httptest.NewRequest(http.MethodPost, tc.endpoint, nil)

			err = tc.handler(
				httpx.NewResponseWriter(httptest.NewRecorder()),
				httpx.NewRequest(req),
				visitorCtx,
			)

			var httpErr *e.HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("expected HTTP error, got %v", err)
			}
			if httpErr.StatusCode() != http.StatusUnauthorized {
				t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, httpErr.StatusCode())
			}
			if got := httpErr.Message(); got != tc.wantSignedOutText {
				t.Fatalf("expected message %q, got %q", tc.wantSignedOutText, got)
			}
		})
	}
}
