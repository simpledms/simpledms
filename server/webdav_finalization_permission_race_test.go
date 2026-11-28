package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	enttenantfile "github.com/simpledms/simpledms/db/enttenant/file"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	enttenantschema "github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/enttenant/user"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/main/common/spacerole"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/main/tenantmembership"
	credentialmodel "github.com/simpledms/simpledms/model/main/webdavcredential"
	spacemodel "github.com/simpledms/simpledms/model/tenant/space"
	usermodel "github.com/simpledms/simpledms/model/tenant/user"
)

// The races of "Finalization Rechecks And Serializes Permission" in
// docs/invariants/webdav_inbox_ingestion.md. A tenant owner changes the credential owner's
// permission at one of two barriers:
//   - before finalization takes its main write lock: the recheck must deny the upload and leave
//     no file, stored file, or reservation;
//   - inside the tenant finalization commit: the change must wait for the committed upload.

// Removing the tenant assignment is a main-DB write; the main write lock serializes it.
func TestWebDAVTenantAssignmentRemovalRacesWithFinalization(t *testing.T) {
	runWebDAVFinalizationRace(t, func(ctx context.Context, f *webDAVRaceFixture) error {
		mainTx, err := f.harness.mainDB.ReadWriteConn.Tx(ctx)
		if err != nil {
			return err
		}
		defer rollbackWebDAVRaceTx(mainTx)
		mainCtx := f.ownerMainContext(ctx, mainTx, false)
		if _, err := tenantmembership.RemoveAccountFromTenant(
			mainCtx,
			f.tenant.ID,
			f.member.ID,
		); err != nil {
			return err
		}
		return mainTx.Commit()
	})
}

// Deleting the tenant user is a tenant-DB write; the tenant write lock serializes it.
func TestWebDAVTenantUserDeletionRacesWithFinalization(t *testing.T) {
	runWebDAVFinalizationRace(t, func(ctx context.Context, f *webDAVRaceFixture) error {
		return f.withOwnerTenantWriteTx(ctx, func(tenantCtx *ctxx.TenantContext) error {
			memberUser, err := tenantCtx.TTx.User.Query().
				Where(user.AccountID(f.member.ID)).
				Only(tenantCtx)
			if err != nil {
				return err
			}
			return usermodel.NewUser(memberUser).Delete(tenantCtx, tenantCtx.User.ID)
		})
	})
}

// Deleting the Space is a tenant-DB write; the tenant write lock serializes it.
func TestWebDAVSpaceDeletionRacesWithFinalization(t *testing.T) {
	runWebDAVFinalizationRace(t, func(ctx context.Context, f *webDAVRaceFixture) error {
		return f.withOwnerTenantWriteTx(ctx, func(tenantCtx *ctxx.TenantContext) error {
			spacex, err := tenantCtx.TTx.Space.Query().
				Where(space.ID(f.space.ID)).
				Only(tenantCtx)
			if err != nil {
				return err
			}
			return spacemodel.NewSpace(spacex).Delete(tenantCtx, tenantCtx.User)
		})
	})
}

func runWebDAVFinalizationRace(
	t *testing.T,
	change func(context.Context, *webDAVRaceFixture) error,
) {
	t.Run("change before finalization fails upload", func(t *testing.T) {
		f := newWebDAVRaceFixture(t)
		original := f.harness.mainDB.ReadWriteConn
		var changeErr error
		driver := &webDAVCommitHookDriver{Driver: original.Driver()}
		// The first main transaction after the body is the finalization's main write lock.
		driver.beforeTx = func() {
			changeErr = change(context.Background(), f)
		}
		f.harness.mainDB.ReadWriteConn = entmain.NewClient(entmain.Driver(driver))
		t.Cleanup(func() { f.harness.mainDB.ReadWriteConn = original })

		rr := f.put(t, driver)
		if driver.armed.Load() {
			t.Fatal("finalization barrier did not run")
		}
		if changeErr != nil {
			t.Fatalf("permission change before finalization: %v", changeErr)
		}
		if rr.Code != http.StatusForbidden {
			t.Fatalf("expected PUT forbidden after permission change, got %d: %s",
				rr.Code, rr.Body.String())
		}
		f.assertNoUploadState(t)
	})

	t.Run("change during finalization commit waits for upload", func(t *testing.T) {
		f := newWebDAVRaceFixture(t)
		original := f.tenantDB.ReadWriteConn
		changeAttempted := false
		var changeErr error
		driver := &webDAVCommitHookDriver{
			Driver:    original.Driver(),
			statement: "INSERT INTO `" + enttenantfile.Table + "`",
		}
		driver.beforeCommit = func() error {
			changeAttempted = true
			changeCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			changeErr = change(changeCtx, f)
			return nil
		}
		f.tenantDB.ReadWriteConn = enttenant.NewClient(enttenant.Driver(driver))
		t.Cleanup(func() { f.tenantDB.ReadWriteConn = original })

		rr := f.put(t, driver)
		if !changeAttempted {
			t.Fatal("tenant finalization commit barrier did not run")
		}
		if !errors.Is(changeErr, context.DeadlineExceeded) {
			t.Fatalf("expected permission change to wait for finalization, got %v", changeErr)
		}
		if rr.Code != http.StatusCreated {
			t.Fatalf("expected PUT created, got %d: %s", rr.Code, rr.Body.String())
		}
		if err := change(context.Background(), f); err != nil {
			t.Fatalf("permission change after finalization: %v", err)
		}
		f.assertCompleteUpload(t)
	})
}

type webDAVRaceFixture struct {
	harness  *actionTestHarness
	owner    *entmain.Account
	member   *entmain.Account
	tenant   *entmain.Tenant
	tenantDB *sqlx.TenantDB
	space    *enttenant.Space
	username string
	secret   string
}

func newWebDAVRaceFixture(t *testing.T) *webDAVRaceFixture {
	t.Helper()
	endpoint := envOrDefault("SIMPLEDMS_S3_ENDPOINT", "localhost:7070")
	conn, err := net.DialTimeout("tcp", endpoint, time.Second)
	if err != nil {
		t.Skipf("S3 endpoint %s unavailable: %v", endpoint, err)
	}
	_ = conn.Close()
	harness := newActionTestHarnessWithSaaSAndS3(t, true)
	owner, tenantx := signUpAccount(t, harness, "webdav-race-owner@example.com")
	member := createTenantUser(
		t,
		harness,
		tenantx,
		"webdav-race-member@example.com",
		tenantrole.User,
	)
	tenantDB := initTenantDB(t, harness, tenantx)

	ownerMainTx, ownerTenantTx, ownerCtx := newTenantContext(
		t,
		harness,
		owner,
		tenantx,
		tenantDB,
	)
	createSpaceViaCmd(t, harness.actions, ownerCtx, "Race Space")
	spacex := ownerTenantTx.Space.Query().Where(space.Name("Race Space")).OnlyX(ownerCtx)
	memberUser := ownerTenantTx.User.Query().Where(user.AccountID(member.ID)).OnlyX(ownerCtx)
	ownerTenantTx.SpaceUserAssignment.Create().
		SetSpaceID(spacex.ID).
		SetUserID(memberUser.ID).
		SetRole(spacerole.User).
		SaveX(ctxx.NewSpaceContext(ownerCtx, spacex))
	commitTestTxs(t, ownerMainTx, ownerTenantTx)

	memberMainTx, memberTenantTx, memberCtx := newTenantContext(
		t,
		harness,
		member,
		tenantx,
		tenantDB,
	)
	memberSpace := memberTenantTx.Space.Query().Where(space.ID(spacex.ID)).OnlyX(memberCtx)
	result, err := credentialmodel.NewCredentialService().CreateOwnerCredential(
		ctxx.NewSpaceContext(memberCtx, memberSpace),
		"Scanner",
		webDAVTestURL(tenantx, spacex, "/"),
		0,
		false,
		credentialmodel.Permissions{CanUploadToInbox: true},
	)
	if err != nil {
		t.Fatalf("create credential: %v", err)
	}
	commitTestTxs(t, memberMainTx, memberTenantTx)

	return &webDAVRaceFixture{
		harness:  harness,
		owner:    owner,
		member:   member,
		tenant:   tenantx,
		tenantDB: tenantDB,
		space:    spacex,
		username: result.Username,
		secret:   result.Secret,
	}
}

func (qq *webDAVRaceFixture) put(
	t *testing.T,
	driver *webDAVCommitHookDriver,
) *httptest.ResponseRecorder {
	t.Helper()
	return putWebDAVFinalizationTestFile(t, qq.harness, driver, qq.username, qq.secret,
		webDAVTestURL(qq.tenant, qq.space, "/Inbox/scan.pdf"))
}

func (qq *webDAVRaceFixture) ownerMainContext(
	ctx context.Context,
	mainTx *entmain.Tx,
	isReadOnly bool,
) *ctxx.MainContext {
	visitorCtx := ctxx.NewVisitorContext(
		ctx,
		mainTx,
		qq.harness.i18n,
		"",
		"",
		true,
		false,
		qq.harness.infra.SystemConfig().CommercialLicenseEnabled(),
	)
	return ctxx.NewMainContext(
		visitorCtx,
		qq.owner,
		qq.harness.i18n,
		qq.harness.mainDB,
		qq.harness.tenantDBs,
		isReadOnly,
	)
}

// withOwnerTenantWriteTx runs fn as tenant owner in a tenant write transaction. The main
// transaction is read-only so the change competes only for the tenant write lock.
func (qq *webDAVRaceFixture) withOwnerTenantWriteTx(
	ctx context.Context,
	fn func(*ctxx.TenantContext) error,
) error {
	mainTx, err := qq.harness.mainDB.ReadOnlyConn.Tx(ctx)
	if err != nil {
		return err
	}
	defer rollbackWebDAVRaceTx(mainTx)
	tenantTx, err := qq.tenantDB.ReadWriteConn.Tx(ctx)
	if err != nil {
		return err
	}
	defer rollbackWebDAVRaceTx(tenantTx)
	mainCtx := qq.ownerMainContext(ctx, mainTx, true)
	ownerUser, err := tenantTx.User.Query().Where(user.AccountID(qq.owner.ID)).Only(mainCtx)
	if err != nil {
		return err
	}
	tenantCtx := ctxx.NewTenantContextWithUser(mainCtx, tenantTx, qq.tenant, ownerUser, false)
	if err := fn(tenantCtx); err != nil {
		return err
	}
	return tenantTx.Commit()
}

func (qq *webDAVRaceFixture) assertNoUploadState(t *testing.T) {
	t.Helper()
	ctx := webDAVRaceInspectionContext()
	conn := qq.tenantDB.ReadOnlyConn
	// The Space root directory is the only file before the upload.
	if count := conn.File.Query().Where(enttenantfile.IsDirectory(false)).CountX(ctx); count != 0 {
		t.Errorf("denied upload left %d files", count)
	}
	if count := conn.StoredFile.Query().CountX(ctx); count != 0 {
		t.Errorf("denied upload left %d stored files", count)
	}
	if count := conn.WebDAVResource.Query().CountX(ctx); count != 0 {
		t.Errorf("denied upload left %d WebDAV reservations", count)
	}
}

func (qq *webDAVRaceFixture) assertCompleteUpload(t *testing.T) {
	t.Helper()
	ctx := webDAVRaceInspectionContext()
	conn := qq.tenantDB.ReadOnlyConn
	filex, err := conn.File.Query().
		Where(enttenantfile.Name("scan.pdf"), enttenantfile.IsInInbox(true)).
		Only(ctx)
	if err != nil {
		t.Fatalf("expected one finalized Inbox file: %v", err)
	}
	storedFiles := filex.QueryVersions().AllX(ctx)
	if len(storedFiles) != 1 {
		t.Fatalf("expected one stored version, got %d", len(storedFiles))
	}
	storedFile := storedFiles[0]
	contentSHA256 := sha256.Sum256([]byte(webDAVFinalizationContent))
	if storedFile.UploadSucceededAt == nil ||
		storedFile.Size != int64(len(webDAVFinalizationContent)) ||
		storedFile.ContentSha256 != hex.EncodeToString(contentSHA256[:]) {
		t.Fatalf("finalized stored file is incomplete: succeeded=%v size=%d",
			storedFile.UploadSucceededAt, storedFile.Size)
	}
}

// webDAVRaceInspectionContext also sees unfinished uploads and rows outside any Space scope.
func webDAVRaceInspectionContext() context.Context {
	return tenantprivacy.DecisionContext(
		enttenantschema.WithUnfinishedUploads(context.Background()),
		tenantprivacy.Allow,
	)
}

func rollbackWebDAVRaceTx(tx interface{ Rollback() error }) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		log.Println(err)
	}
}
