package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	mainprivacy "github.com/simpledms/simpledms/db/entmain/privacy"
	"github.com/simpledms/simpledms/db/entmain/tenantaccountassignment"
	"github.com/simpledms/simpledms/db/entmain/webdavcredential"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/model/main/common/spacerole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// Creating a credential requires the same active tenant assignment as using one.
func TestCreateWebDAVCredentialCmdRejectsExpiredTenantAssignment(t *testing.T) {
	t.Setenv("SIMPLEDMS_PUBLIC_ORIGIN", "")
	harness := newActionTestHarnessWithSaaS(t, true)
	ownerAccount, tenantx := signUpAccount(t, harness, "webdav-create-expiry-owner@example.com")
	memberAccount := createTenantUser(
		t,
		harness,
		tenantx,
		"webdav-create-expiry-member@example.com",
		tenantrole.User,
	)
	setAccountPasswordForTest(t, harness, memberAccount.ID, identityTestPassword)
	memberAccount = harness.mainDB.ReadWriteConn.Account.GetX(t.Context(), memberAccount.ID)
	tenantDB := initTenantDB(t, harness, tenantx)

	ownerMainTx, ownerTenantTx, ownerCtx := newTenantContext(
		t,
		harness,
		ownerAccount,
		tenantx,
		tenantDB,
	)
	createSpaceViaCmd(t, harness.actions, ownerCtx, "Expiry Space")
	spacex := ownerTenantTx.Space.Query().Where(space.Name("Expiry Space")).OnlyX(ownerCtx)
	memberUser := ownerTenantTx.User.Query().Where(user.AccountID(memberAccount.ID)).OnlyX(ownerCtx)
	ownerTenantTx.SpaceUserAssignment.Create().
		SetSpaceID(spacex.ID).
		SetUserID(memberUser.ID).
		SetRole(spacerole.User).
		SaveX(ctxx.NewSpaceContext(ownerCtx, spacex))
	commitTestTxs(t, ownerMainTx, ownerTenantTx)

	harness.mainDB.ReadWriteConn.TenantAccountAssignment.Update().
		Where(
			tenantaccountassignment.AccountID(memberAccount.ID),
			tenantaccountassignment.TenantID(tenantx.ID),
		).
		SetExpiresAt(time.Now().Add(-time.Minute)).
		ExecX(mainprivacy.DecisionContext(context.Background(), mainprivacy.Allow))

	form := url.Values{}
	form.Set("Destination", tenantx.PublicID.String()+":"+spacex.PublicID.String())
	form.Set("Label", "Expired scanner")
	var createErr error
	err := withMainContext(t, harness, memberAccount, func(
		_ *entmain.Tx,
		mainCtx *ctxx.MainContext,
	) error {
		createErr = harness.actions.Dashboard.CreateWebDAVCredentialCmd.Handler(
			httpx.NewResponseWriter(httptest.NewRecorder()),
			httpx.NewRequest(newConfirmedWebDAVCredentialRequest(
				"/-/dashboard/create-webdav-credential-cmd",
				form,
			)),
			mainCtx,
		)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Either the destination listing or the scope resolver may deny; both are 403.
	var httpErr *e.HTTPError
	if !errors.As(createErr, &httpErr) || httpErr.StatusCode() != http.StatusForbidden {
		t.Fatalf("expected forbidden destination, got %v", createErr)
	}
	count := harness.mainDB.ReadOnlyConn.WebDAVCredential.Query().
		Where(webdavcredential.AccountID(memberAccount.ID)).
		CountX(mainprivacy.DecisionContext(context.Background(), mainprivacy.Allow))
	if count != 0 {
		t.Fatalf("expected no credential for expired assignment, got %d", count)
	}
}
