package webdav

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/common/txx"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	mainprivacy "github.com/simpledms/simpledms/db/entmain/privacy"
	_ "github.com/simpledms/simpledms/db/entmain/runtime"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/i18n"
	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/systemconfig"
	credentialmodel "github.com/simpledms/simpledms/model/main/webdavcredential"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
)

// The reservation and rename context holds an already committed read-only main transaction, so it
// must not claim a writable one that main write helpers would reuse.
func TestTenantWriteSpaceContextReportsReadOnlyMainTransaction(t *testing.T) {
	requestCtx := newWebDAVTestRequestContext(t)
	allowCtx := webDAVTestMainContext()

	tenantTx, spaceCtx, err := requestCtx.tenantWriteSpaceContext()
	if err != nil {
		t.Fatalf("tenant write space context: %v", err)
	}
	defer rollbackTenantTx(tenantTx, new(bool))

	if !spaceCtx.MainCtx().IsReadOnlyTx() {
		t.Error("context reports a writable main transaction over a read-only one")
	}
	if spaceCtx.TenantCtx().IsReadOnlyTx() {
		t.Error("context reports a read-only tenant transaction over a writable one")
	}
	if _, err := txx.WithMainWriteTx(spaceCtx, func(mainTx *entmain.Tx) (int, error) {
		return mainTx.Account.Query().Count(allowCtx)
	}); err != nil {
		t.Errorf("main write helper failed on the reservation context: %v", err)
	}
}

// The upload phase runs after the reservation has committed both transactions, so its context
// must make transaction helpers open fresh transactions instead of reusing the closed ones.
func TestReserveUploadReturnsContextThatOpensFreshTransactions(t *testing.T) {
	requestCtx := newWebDAVTestRequestContext(t)
	pathx, ok := parseWebDAVSuffix("/Inbox/scan.pdf", nil)
	if !ok {
		t.Fatal("invalid test path")
	}
	reservation, err := requestCtx.reserveUpload(pathx)
	if err != nil {
		t.Fatalf("reserve upload: %v", err)
	}
	uploadCtx := reservation.uploadCtx

	countSpaces := func(ctx *ctxx.SpaceContext) (int, error) {
		return ctx.TTx.Space.Query().Count(ctx)
	}
	if _, err := txx.WithTenantWriteSpaceTx(uploadCtx, countSpaces); err != nil {
		t.Errorf("tenant write helper failed on the upload context: %v", err)
	}
	if _, err := txx.WithTenantReadSpaceTx(uploadCtx, countSpaces); err != nil {
		t.Errorf("tenant read helper failed on the upload context: %v", err)
	}
	if _, err := txx.WithMainWriteTx(uploadCtx, func(mainTx *entmain.Tx) (int, error) {
		return mainTx.Account.Query().Count(webDAVTestMainContext())
	}); err != nil {
		t.Errorf("main write helper failed on the upload context: %v", err)
	}
}

func newWebDAVTestRequestContext(t *testing.T) *webDAVRequestContext {
	t.Helper()
	mainDB := newWebDAVTestMainDB(t)
	allowCtx := webDAVTestMainContext()
	now := time.Now()
	accountx := mainDB.ReadWriteConn.Account.Create().
		SetEmail(entx.NewCIText("webdav-owner@example.com")).
		SetFirstName("Web").
		SetLastName("DAV").
		SetLanguage(language.English).
		SetRole(mainrole.User).
		SaveX(allowCtx)
	tenantx := mainDB.ReadWriteConn.Tenant.Create().
		SetName("Tenant").
		SetCountry(country.Switzerland).
		SetPlan(plan.Trial).
		SetTermsOfServiceAccepted(now).
		SetPrivacyPolicyAccepted(now).
		SaveX(allowCtx)
	mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(tenantx.ID).
		SetAccountID(accountx.ID).
		SetRole(tenantrole.Owner).
		SaveX(allowCtx)

	tenantDB := newWebDAVCleanupTenantDB(t)
	tenantCtx := webDAVCleanupTestContext()
	tenantDB.ReadWriteConn.User.Create().
		SetAccountID(accountx.ID).
		SetRole(tenantrole.Owner).
		SetEmail(entx.NewCIText("webdav-owner@example.com")).
		SetFirstName("Web").
		SaveX(tenantCtx)
	spacex := tenantDB.ReadWriteConn.Space.Create().SetName("Inbox Space").SaveX(tenantCtx)
	tenantDB.ReadWriteConn.File.Create().
		SetName("Inbox Space").
		SetIsDirectory(true).
		SetIndexedAt(now).
		SetModifiedAt(now).
		SetSpaceID(spacex.ID).
		SetIsRootDir(true).
		SaveX(tenantCtx)
	dbs := tenantdbs.NewTenantDBs(nil)
	dbs.Store(tenantx.ID, tenantDB)

	return &webDAVRequestContext{
		Context: context.Background(),
		handler: &Handler{
			mainDB:    mainDB,
			tenantDBs: dbs,
			infra: common.NewInfra(
				nil,
				"",
				// Reservation only creates database rows; no object storage client is needed.
				filesystem.NewS3FileSystem(
					nil,
					"",
					filesystem.NewFileSystem(), //nolint:staticcheck // S3FileSystem requires it.
					false,
					filesystem.NewStorageQuota(false),
				),
				nil,
				nil,
				&systemconfig.SystemConfig{},
			),
			i18n: i18n.NewI18n(),
		},
		credential: &credentialmodel.AuthRecord{
			AccountID: accountx.ID,
			TenantID:  tenantx.ID,
		},
		tenantPublicID: tenantx.PublicID.String(),
		spacePublicID:  spacex.PublicID.String(),
	}
}

func webDAVTestMainContext() context.Context {
	return mainprivacy.DecisionContext(context.Background(), mainprivacy.Allow)
}

func newWebDAVTestMainDB(t *testing.T) *sqlx.MainDB {
	t.Helper()
	mainDB := sqlx.NewMainDB(filepath.Join(t.TempDir(), "main.sqlite3"))
	t.Cleanup(func() {
		if err := mainDB.Close(); err != nil {
			t.Fatal(err)
		}
	})
	if err := mainDB.ReadWriteConn.Schema.Create(webDAVTestMainContext()); err != nil {
		t.Fatalf("create main schema: %v", err)
	}
	return mainDB
}
