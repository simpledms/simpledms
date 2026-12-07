package server

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/common/txx"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/util/e"
)

// The fresh read transaction refuses like the write helper when the tenant user was deleted
// after the request's transaction started.
func TestWithTenantReadSpaceTxRefusesUserDeletedAfterRequestStarted(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, tenantx := signUpAccount(t, harness, "read-tx-deleted-user@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	spaceCtx := newReadOnlySpaceContextAfterCreatingSpace(t, harness, accountx, tenantx, tenantDB)

	tenantDB.ReadWriteConn.User.Update().
		Where(user.AccountID(accountx.ID)).
		SetDeletedAt(time.Now()).
		ExecX(privacy.DecisionContext(context.Background(), privacy.Allow))

	assertReadSpaceTxForbidden(t, spaceCtx, "You are not allowed to access this organization.")
}

// The fresh read transaction refuses like the write helper when the Space was deleted after
// the request's transaction started.
func TestWithTenantReadSpaceTxRefusesSpaceDeletedAfterRequestStarted(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, tenantx := signUpAccount(t, harness, "read-tx-deleted-space@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	spaceCtx := newReadOnlySpaceContextAfterCreatingSpace(t, harness, accountx, tenantx, tenantDB)

	tenantDB.ReadWriteConn.Space.UpdateOneID(spaceCtx.Space.ID).
		SetDeletedAt(time.Now()).
		ExecX(privacy.DecisionContext(context.Background(), privacy.Allow))

	assertReadSpaceTxForbidden(t, spaceCtx, "You are not allowed to access this Space.")
}

func assertReadSpaceTxForbidden(t *testing.T, spaceCtx *ctxx.SpaceContext, wantMessage string) {
	t.Helper()

	isCalled := false
	_, err := txx.WithTenantReadSpaceTx(spaceCtx, func(*ctxx.SpaceContext) (struct{}, error) {
		isCalled = true
		return struct{}{}, nil
	})
	var httpErr *e.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode() != http.StatusForbidden ||
		httpErr.Message() != wantMessage {
		t.Fatalf("expected 403 %q, got %v", wantMessage, err)
	}
	if isCalled {
		t.Fatal("expected fn not to run")
	}
}

// newReadOnlySpaceContextAfterCreatingSpace returns a read-only Space context like the router
// builds for a query; its transactions stay open until the test ends.
func newReadOnlySpaceContextAfterCreatingSpace(
	t *testing.T,
	harness *actionTestHarness,
	accountx *entmain.Account,
	tenantx *entmain.Tenant,
	tenantDB *sqlx.TenantDB,
) *ctxx.SpaceContext {
	t.Helper()

	writeMainTx, writeTenantTx, writeCtx := newTenantContext(
		t, harness, accountx, tenantx, tenantDB,
	)
	createSpaceViaCmd(t, harness.actions, writeCtx, "Read Space")
	commitTestTxs(t, writeMainTx, writeTenantTx)

	mainTx, err := harness.mainDB.ReadOnlyConn.Tx(context.Background())
	if err != nil {
		t.Fatalf("start main tx: %v", err)
	}
	t.Cleanup(func() { _ = mainTx.Rollback() })
	tenantTx, err := tenantDB.ReadOnlyConn.Tx(context.Background())
	if err != nil {
		t.Fatalf("start tenant tx: %v", err)
	}
	t.Cleanup(func() { _ = tenantTx.Rollback() })

	visitorCtx := ctxx.NewVisitorContext(
		context.Background(),
		mainTx,
		harness.i18n,
		"",
		"",
		true,
		false,
		harness.infra.SystemConfig().CommercialLicenseEnabled(),
	)
	mainCtx := ctxx.NewMainContext(
		visitorCtx,
		accountx,
		harness.i18n,
		harness.mainDB,
		harness.tenantDBs,
		true,
	)
	tenantCtx := loadTenantContext(t, mainCtx, tenantTx, tenantx, true)
	spacex := tenantTx.Space.Query().Where(space.Name("Read Space")).OnlyX(tenantCtx)
	return ctxx.NewSpaceContext(tenantCtx, spacex)
}
