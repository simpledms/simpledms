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
	"github.com/simpledms/simpledms/db/entmain"
	mainprivacy "github.com/simpledms/simpledms/db/entmain/privacy"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// The creator chooses the credential's permissions; a credential without any is rejected.
func TestCreateWebDAVCredentialCmdStoresChosenPermissions(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", "")
	harness := newActionTestHarnessWithSaaS(t, true)
	accountx, tenantx := signUpAccount(t, harness, "webdav-permissions@example.com")
	setAccountPasswordForTest(t, harness, accountx.ID, identityTestPassword)
	accountx = harness.mainDB.ReadWriteConn.Account.GetX(t.Context(), accountx.ID)
	tenantDB := initTenantDB(t, harness, tenantx)
	mainTx, tenantTx, tenantCtx := newTenantContext(t, harness, accountx, tenantx, tenantDB)
	createSpaceViaCmd(t, harness.actions, tenantCtx, "Permission Space")
	spacex := tenantTx.Space.Query().Where(space.Name("Permission Space")).OnlyX(tenantCtx)
	commitTestTxs(t, mainTx, tenantTx)

	create := func(form url.Values) (string, error) {
		t.Helper()
		form.Set("Destination", tenantx.PublicID.String()+":"+spacex.PublicID.String())
		rr := httptest.NewRecorder()
		var createErr error
		err := withMainContext(t, harness, accountx, func(_ *entmain.Tx, mainCtx *ctxx.MainContext) error {
			createErr = harness.actions.Dashboard.CreateWebDAVCredentialCmd.Handler(
				httpx.NewResponseWriter(rr),
				httpx.NewRequest(newConfirmedWebDAVCredentialRequest(
					"/-/dashboard/create-webdav-credential-cmd", form,
				)),
				mainCtx,
			)
			return createErr
		})
		if err != nil && !errors.Is(err, createErr) {
			t.Fatal(err)
		}
		return rr.Body.String(), createErr
	}

	_, err := create(url.Values{"Label": {"Nothing allowed"}})
	var httpErr *e.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode() != http.StatusBadRequest {
		t.Fatalf("expected a credential without permissions rejected, got %v", err)
	}

	body, err := create(url.Values{"Label": {"Archive reader"}, "CanReadFiles": {"true"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "WebDAV Files URL") || strings.Contains(body, "WebDAV Inbox URL") {
		t.Fatal("secret dialog must show the Files URL and hide the Inbox URL")
	}

	credentials := harness.mainDB.ReadOnlyConn.WebDAVCredential.Query().
		AllX(mainprivacy.DecisionContext(context.Background(), mainprivacy.Allow))
	if len(credentials) != 1 {
		t.Fatalf("expected one persisted credential, got %d", len(credentials))
	}
	if got := credentials[0]; got.CanUploadToInbox || got.CanReadInbox || !got.CanReadFiles {
		t.Fatalf("persisted permissions upload=%t readInbox=%t readFiles=%t, want only read files",
			got.CanUploadToInbox, got.CanReadInbox, got.CanReadFiles)
	}
}
