package server

import (
	"context"
	"errors"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	entmainaccount "github.com/simpledms/simpledms/db/entmain/account"
	entmaintenant "github.com/simpledms/simpledms/db/entmain/tenant"
	credentialmodel "github.com/simpledms/simpledms/model/main/mcpcredential"
	"github.com/simpledms/simpledms/util/e"
)

// Only a missing account or tenant is an unavailable destination; a failing database is an
// internal error.
func TestMCPAccountAndTenantLookupDatabaseErrorsAreNotReportedAsForbidden(t *testing.T) {
	h := newActionTestHarness(t)
	f := newMCPFixture(t, h, "lookup-error")
	original := h.mainDB.ReadOnlyConn
	t.Cleanup(func() { h.mainDB.ReadOnlyConn = original })
	failQueriesOn := func(table string) {
		h.mainDB.ReadOnlyConn = entmain.NewClient(entmain.Driver(&mcpQueryErrorDriver{
			Driver:    original.Driver(),
			statement: "FROM `" + table + "`",
		}))
	}
	service := credentialmodel.NewCredentialService()

	for _, table := range []string{entmainaccount.Table, entmaintenant.Table} {
		failQueriesOn(table)
		_, err := service.Execute(
			context.Background(), h.mainDB, h.tenantDBs, h.i18n, false, f.token,
			func(*ctxx.SpaceContext, *entmain.MCPCredential) error {
				t.Fatalf("operation ran despite the failed %s lookup", table)
				return nil
			},
		)
		assertMCPDatabaseErrorNotForbidden(t, "execute "+table, err)
	}

	failQueriesOn(entmaintenant.Table)
	mainTx, err := h.mainDB.ReadOnlyConn.Tx(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mainTx.Rollback() })
	visitor := ctxx.NewVisitorContext(
		context.Background(), mainTx, h.i18n, "", "UTC", false, false, false,
	)
	mainCtx := ctxx.NewMainContext(visitor, f.account, h.i18n, h.mainDB, h.tenantDBs, true)
	_, _, err = service.Scope(mainCtx, f.tenant.PublicID.String(), "space")
	assertMCPDatabaseErrorNotForbidden(t, "scope", err)
}

func assertMCPDatabaseErrorNotForbidden(t *testing.T, name string, err error) {
	t.Helper()
	var httpErr *e.HTTPError
	if errors.As(err, &httpErr) {
		t.Errorf("%s: database error reported as HTTP %d %q",
			name, httpErr.StatusCode(), httpErr.Message())
		return
	}
	if !errors.Is(err, errMCPInjectedQuery) {
		t.Errorf("%s: expected the injected database error, got %v", name, err)
	}
}
