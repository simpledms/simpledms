package scheduler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"runtime/debug"
	"sort"
	"strconv"
	"testing"
	"time"

	"entgo.io/ent/privacy"
	"filippo.io/age"
	// production migrations of tenant DBs, see main.go
	_ "github.com/golang-migrate/migrate/v4/database/sqlite3"

	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/migrate"
	"github.com/simpledms/simpledms/db/enttenant/predicate"
	enttenantschema "github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/encryptor"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	previewmodel "github.com/simpledms/simpledms/model/tenant/previewconversion"
	webdavresourcemodel "github.com/simpledms/simpledms/model/tenant/webdavresource"
	"github.com/simpledms/simpledms/pathx"
)

const (
	healthyTenantID = int64(42)
	brokenTenantID  = int64(43)
	tmpPath         = "tenants/tenant/tmp"
)

// Database errors in a tenant DB must not stop the scheduler step for the other tenants.
func TestSchedulerStepsSkipTenantWhoseDatabaseFails(t *testing.T) {
	closed := newClosedTestTenantDB
	withoutStoredFiles := func(t *testing.T) *sqlx.TenantDB {
		return newTestTenantDBWithoutTable(t, "stored_files")
	}

	testCases := []struct {
		name   string
		broken func(t *testing.T) *sqlx.TenantDB
		// test runs the step on a scheduler with both tenants and checks the healthy tenant
		test func(t *testing.T, ctx context.Context, healthy *sqlx.TenantDB, scheduler *Scheduler)
	}{
		{
			name:   "copy temporary files",
			broken: closed,
			test: func(
				t *testing.T,
				ctx context.Context,
				healthy *sqlx.TenantDB,
				scheduler *Scheduler,
			) {
				content := []byte("0123456789")
				contentSHA256 := sha256.Sum256(content)
				storedFilex := createStoredFileWithTempObject(t, ctx, healthy, tmpPath, "file.pdf").
					Update().
					SetStoragePath("tenants/tenant/files").
					SetSizeInStorage(int64(len(content))).
					SetSha256(hex.EncodeToString(contentSHA256[:])).
					SetUploadSucceededAt(time.Now()).
					SaveX(ctx)
				serveContent := func(rw http.ResponseWriter, _ *http.Request) {
					rw.Header().Set("Content-Length", strconv.Itoa(len(content)))
					rw.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
					rw.Header().Set("ETag", `"etag"`)
					_, _ = rw.Write(content)
				}
				scheduler.s3Client = newTestS3Client(t, serveContent)
				fileSystem := filesystem.NewS3FileSystem(
					scheduler.s3Client,
					"bucket",
					filesystem.NewFileSystem(), //nolint:staticcheck // S3FileSystem requires it.
					false,
					nil,
				)
				scheduler.infra = common.NewInfra(nil, t.TempDir(), fileSystem, nil, nil, nil)

				runWithoutPanic(t, func() { scheduler.copyTempFilesToFinalDest(ctx) })

				storedFilex = healthy.ReadOnlyConn.StoredFile.GetX(ctx, storedFilex.ID)
				if storedFilex.CopiedToFinalDestinationAt == nil {
					t.Fatal("file of healthy tenant was not copied")
				}
			},
		},
		{
			name:   "delete processed temporary files",
			broken: closed,
			test: func(
				t *testing.T,
				ctx context.Context,
				healthy *sqlx.TenantDB,
				scheduler *Scheduler,
			) {
				storedFilex := createStoredFileWithTempObject(t, ctx, healthy, tmpPath, "file.pdf").
					Update().
					SetUploadSucceededAt(time.Now()).
					SetCopiedToFinalDestinationAt(time.Now().Add(-6 * time.Minute)).
					SaveX(ctx)

				runWithoutPanic(t, func() { scheduler.deleteProcessedTempFiles(ctx) })

				storedFilex = healthy.ReadOnlyConn.StoredFile.GetX(ctx, storedFilex.ID)
				if storedFilex.DeletedTemporaryFileAt == nil {
					t.Fatal("temporary object of healthy tenant was not deleted")
				}
			},
		},
		{
			name:   "recover stale uploads, WebDAV resources",
			broken: closed,
			test:   testRecoverStaleTenantUploadsOfHealthyTenant,
		},
		{
			name:   "recover stale uploads, stored files",
			broken: withoutStoredFiles,
			test:   testRecoverStaleTenantUploadsOfHealthyTenant,
		},
		{
			name:   "release stale WebDAV aliases",
			broken: closed,
			test: func(
				t *testing.T,
				ctx context.Context,
				healthy *sqlx.TenantDB,
				scheduler *Scheduler,
			) {
				space := healthy.ReadWriteConn.Space.Create().SetID(1).SetName("Space").SaveX(ctx)
				filex := healthy.ReadWriteConn.File.Create().
					SetSpaceID(space.ID).
					SetName("done.pdf").
					SetIsDirectory(false).
					SetIsInInbox(false).
					SetIndexedAt(time.Now()).
					SaveX(ctx)
				alias := healthy.ReadWriteConn.WebDAVResource.Create().
					SetSpaceID(space.ID).
					SetCredentialPublicID(entx.NewCIText("credential")).
					SetFileID(filex.ID).
					SetDavPath("/Inbox/done.pdf").
					SetState(webdavresourcemodel.Active).
					SaveX(ctx)

				runWithoutPanic(t, func() { scheduler.releaseStaleWebDAVAliases(ctx) })

				_, err := healthy.ReadOnlyConn.WebDAVResource.Get(ctx, alias.ID)
				if !enttenant.IsNotFound(err) {
					t.Fatalf("stale alias of healthy tenant was not released: %v", err)
				}
			},
		},
		{
			name:   "OCR pending files",
			broken: closed,
			test: func(
				t *testing.T,
				ctx context.Context,
				healthy *sqlx.TenantDB,
				scheduler *Scheduler,
			) {
				space := healthy.ReadWriteConn.Space.Create().SetID(1).SetName("Space").SaveX(ctx)
				source := createPreviewSource(t, ctx, healthy, space.ID, "a.pdf", "application/pdf")
				filex := source.QueryFileVersions().QueryFile().OnlyX(ctx)

				var processedIDs []int64
				runWithoutPanic(t, func() {
					scheduler.processOCRPendingFiles(
						ctx,
						[]predicate.File{},
						func(
							_ context.Context,
							_ *sqlx.TenantDB,
							_ *age.X25519Identity,
							fileToProcess *enttenant.File,
						) bool {
							processedIDs = append(processedIDs, fileToProcess.ID)
							return true
						},
					)
				})

				if len(processedIDs) != 1 || processedIDs[0] != filex.ID {
					t.Fatalf("processed files = %v, want healthy file %d", processedIDs, filex.ID)
				}
			},
		},
		{
			name:   "convert previews",
			broken: closed,
			test: func(
				t *testing.T,
				ctx context.Context,
				healthy *sqlx.TenantDB,
				scheduler *Scheduler,
			) {
				// without a tenant row the new conversion is not processed, which would need
				// Gotenberg
				scheduler.mainDB.ReadWriteConn.Tenant.DeleteOneID(healthyTenantID).ExecX(ctx)
				space := healthy.ReadWriteConn.Space.Create().SetID(1).SetName("Space").SaveX(ctx)
				source := createPreviewSource(t, ctx, healthy, space.ID, "a.md", "text/markdown")

				runWithoutPanic(t, func() { scheduler.convertPreviewsOnce(ctx) })

				conversion, err := healthy.ReadOnlyConn.PreviewConversion.Query().Only(ctx)
				if err != nil {
					t.Fatalf("preview conversion of healthy tenant was not discovered: %v", err)
				}
				if conversion.SourceStoredFileID != source.ID {
					t.Fatalf("conversion source = %d, want %d",
						conversion.SourceStoredFileID, source.ID)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
			mainDB := newTestMainDB(t)
			createTestTenant(t, mainDB, healthyTenantID, time.Now())
			healthy := newTestTenantDB(t)
			tenantDBs := tenantdbs.NewTenantDBs(nil)
			tenantDBs.Store(healthyTenantID, healthy)
			tenantDBs.Store(brokenTenantID, testCase.broken(t))
			scheduler := newTestScheduler(t, mainDB, tenantDBs)

			testCase.test(t, ctx, healthy, scheduler)
		})
	}
}

func testRecoverStaleTenantUploadsOfHealthyTenant(
	t *testing.T,
	ctx context.Context,
	healthy *sqlx.TenantDB,
	scheduler *Scheduler,
) {
	t.Helper()
	ctxWithIncomplete := enttenantschema.WithUnfinishedUploads(ctx)
	storedFilex := createStoredFileWithTempObject(t, ctx, healthy, tmpPath, "file.pdf").
		Update().
		SetUploadLastProgressAt(time.Now().Add(-2 * time.Hour)).
		SaveX(ctxWithIncomplete)

	runWithoutPanic(t, func() { scheduler.recoverStaleTenantUploads(ctx) })

	storedFilex = healthy.ReadOnlyConn.StoredFile.GetX(ctxWithIncomplete, storedFilex.ID)
	if storedFilex.UploadFailedAt == nil {
		t.Fatal("stale upload of healthy tenant was not claimed for cleanup")
	}
}

// Each preview step is run on its own, because a closed DB fails at the first query of the pass.
func TestPreviewStepsSurviveTenantDatabaseErrors(t *testing.T) {
	noTenant := func() (*entmain.Tenant, error) { return nil, errors.New("tenant not loaded") }
	testCases := []struct {
		name string
		step func(ctx context.Context, scheduler *Scheduler, tenantDB *sqlx.TenantDB)
	}{
		{
			name: "discover",
			step: func(ctx context.Context, scheduler *Scheduler, tenantDB *sqlx.TenantDB) {
				scheduler.discoverPreviewConversions(ctx, tenantDB)
			},
		},
		{
			name: "reconcile",
			step: func(ctx context.Context, scheduler *Scheduler, tenantDB *sqlx.TenantDB) {
				scheduler.reconcilePreviewConversions(ctx, tenantDB, noTenant)
			},
		},
		{
			name: "recover invalid ready",
			step: func(ctx context.Context, scheduler *Scheduler, tenantDB *sqlx.TenantDB) {
				scheduler.recoverInvalidReadyPreviewConversions(ctx, tenantDB)
			},
		},
		{
			name: "recover stale claims",
			step: func(ctx context.Context, scheduler *Scheduler, tenantDB *sqlx.TenantDB) {
				scheduler.recoverStalePreviewClaims(ctx, tenantDB)
			},
		},
		{
			name: "cleanup orphaned",
			step: func(ctx context.Context, scheduler *Scheduler, tenantDB *sqlx.TenantDB) {
				scheduler.cleanupOrphanedPreviewConversions(ctx, tenantDB)
			},
		},
		{
			name: "process due",
			step: func(ctx context.Context, scheduler *Scheduler, tenantDB *sqlx.TenantDB) {
				scheduler.processDuePreviewConversions(ctx, tenantDB, noTenant)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
			tenantDB := newClosedTestTenantDB(t)
			scheduler := newTestScheduler(t, newTestMainDB(t), newTestTenantDBs(tenantDB))
			runWithoutPanic(t, func() { testCase.step(ctx, scheduler, tenantDB) })
		})
	}

	t.Run("cleanup orphaned keeps conversion if its versions cannot be read", func(t *testing.T) {
		ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
		tenantDB := newTestTenantDB(t)
		source := tenantDB.ReadWriteConn.StoredFile.Create().
			SetFilename("README.md").
			SetSize(10).
			SetSizeInStorage(10).
			SetMimeType("text/markdown").
			SetStorageType(storagetype.S3).
			SetStoragePath("tenant/final").
			SetStorageFilename("README.md").
			SetTemporaryStoragePath("tenant/tmp").
			SetTemporaryStorageFilename("README.md").
			SetUploadSucceededAt(time.Now()).
			SetCopiedToFinalDestinationAt(time.Now()).
			SaveX(ctx)
		conversion := tenantDB.ReadWriteConn.PreviewConversion.Create().
			SetSourceID(source.ID).
			SetStatus(previewmodel.Pending).
			SaveX(ctx)
		dropTestTable(t, tenantDB, "file_versions")

		runWithoutPanic(t, func() {
			(&Scheduler{}).cleanupOrphanedPreviewConversions(ctx, tenantDB)
		})

		if _, err := tenantDB.ReadOnlyConn.PreviewConversion.Get(ctx, conversion.ID); err != nil {
			t.Fatalf("conversion was deleted although its versions could not be read: %v", err)
		}
	})
}

// Database errors in the main DB skip the step; the pass goes on with the next step.
func TestSchedulerStepsSurviveMainDatabaseErrors(t *testing.T) {
	testCases := []struct {
		name string
		step func(ctx context.Context, scheduler *Scheduler)
	}{
		{
			name: "delete temporary account files",
			step: func(ctx context.Context, scheduler *Scheduler) {
				scheduler.deleteTempAccountFiles(ctx)
			},
		},
		{
			name: "recover stale account conversions",
			step: func(ctx context.Context, scheduler *Scheduler) {
				scheduler.recoverStaleAccountConversions(ctx)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
			scheduler := &Scheduler{
				mainDB:    newClosedTestMainDB(t),
				tenantDBs: tenantdbs.NewTenantDBs(nil),
				infra:     newEmptyTestObjectStoreInfra(t),
			}
			runWithoutPanic(t, func() { testCase.step(ctx, scheduler) })
		})
	}

	t.Run("initialize pending tenants", func(t *testing.T) {
		ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
		scheduler := &Scheduler{
			mainDB:    newClosedTestMainDB(t),
			tenantDBs: tenantdbs.NewTenantDBs(nil),
		}
		var initialized int
		runWithoutPanic(t, func() {
			initialized = scheduler.initializePendingTenants(ctx, false, t.TempDir(), nil)
		})
		if initialized != 0 {
			t.Fatalf("initialized tenants = %d, want 0", initialized)
		}
	})
}

// The orphan scan deletes every old object that is not known to be live, so it must not run
// with an incomplete set of live objects. Each case holds old objects under the temporary
// prefixes of an account and two tenants, so a scan that ran would list and delete them.
func TestOrphanScanSkippedWhenLiveObjectsCannotBeLoaded(t *testing.T) {
	testCases := []struct {
		name string
		// breaks the main DB or the broken tenant's DB
		breakDB func(t *testing.T, fixture *orphanScanFixture)
	}{
		{
			name: "temporary account files",
			breakDB: func(t *testing.T, fixture *orphanScanFixture) {
				execMainDB(t, fixture.mainDB, "DROP TABLE temporary_files")
			},
		},
		{
			name: "accounts",
			breakDB: func(t *testing.T, fixture *orphanScanFixture) {
				// dropping is not possible while temporary files reference the account
				execMainDB(t, fixture.mainDB, "ALTER TABLE accounts RENAME TO unavailable_accounts")
			},
		},
		{
			name: "stored files of a tenant",
			breakDB: func(t *testing.T, fixture *orphanScanFixture) {
				if err := fixture.broken.ReadWriteConn.Close(); err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
			fixture := newOrphanScanFixture(t, ctx)
			testCase.breakDB(t, fixture)

			runWithoutPanic(t, func() { fixture.scheduler.deleteOrphanTemporaryObjects(ctx) })

			if got := fixture.store.listCount(); got != 0 {
				t.Fatalf("list requests = %d, want 0 because the scan must be skipped", got)
			}
			if deleted := fixture.store.deleted(); len(deleted) != 0 {
				t.Fatalf("deleted objects = %v, want none because the scan must be skipped", deleted)
			}
		})
	}
}

func TestOrphanScanDeletesOnlyUnreferencedOldTemporaryObjects(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	fixture := newOrphanScanFixture(t, ctx)

	fixture.scheduler.deleteOrphanTemporaryObjects(ctx)

	if fixture.store.listCount() == 0 {
		t.Fatal("orphan scan did not list any prefix")
	}
	deleted := fixture.store.deleted()
	if len(deleted) != len(fixture.orphanKeys) {
		t.Fatalf("deleted objects = %v, want %v", deleted, fixture.orphanKeys)
	}
	for i, key := range fixture.orphanKeys {
		if deleted[i] != key {
			t.Fatalf("deleted objects = %v, want %v", deleted, fixture.orphanKeys)
		}
	}
}

// orphanScanFixture has an account and two tenants (healthy and broken, both with a main-DB
// row and an open DB). Under each temporary prefix the store holds an old object referenced by
// a row (live), an old unreferenced object (orphan) and a recent unreferenced object.
type orphanScanFixture struct {
	mainDB     *sqlx.MainDB
	broken     *sqlx.TenantDB
	store      *testObjectStore
	scheduler  *Scheduler
	orphanKeys []string // sorted
}

func newOrphanScanFixture(t *testing.T, ctx context.Context) *orphanScanFixture {
	t.Helper()
	mainDB := newTestMainDB(t)
	owner := createTestAccount(t, mainDB)
	now := time.Now()
	old := now.Add(-2 * orphanTemporaryObjectGrace)
	store, client := newTestObjectStore(t)
	fixture := &orphanScanFixture{
		mainDB: mainDB,
		broken: newNamedTestTenantDB(t, "scheduler-broken-tenant-test"),
		store:  store,
	}
	putObjects := func(prefix string) {
		store.put(prefix+"/live.pdf", old)
		store.put(prefix+"/orphan.pdf", old)
		store.put(prefix+"/recent.pdf", now)
		fixture.orphanKeys = append(fixture.orphanKeys, prefix+"/orphan.pdf")
	}

	accountPrefix := pathx.S3TemporaryAccountStoragePrefix(owner.PublicID.String())
	createTemporaryFileWithObject(t, ctx, mainDB, owner.ID, accountPrefix, "live.pdf")
	putObjects(accountPrefix)

	tenantDBs := tenantdbs.NewTenantDBs(nil)
	for tenantID, tenantDB := range map[int64]*sqlx.TenantDB{
		healthyTenantID: newTestTenantDB(t),
		brokenTenantID:  fixture.broken,
	} {
		createTestTenant(t, mainDB, tenantID, now)
		tenantPrefix := pathx.S3TemporaryStoragePrefix(
			mainDB.ReadOnlyConn.Tenant.GetX(ctx, tenantID).PublicID.String(),
		)
		createStoredFileWithTempObject(t, ctx, tenantDB, tenantPrefix, "live.pdf")
		putObjects(tenantPrefix)
		tenantDBs.Store(tenantID, tenantDB)
	}
	sort.Strings(fixture.orphanKeys)

	fixture.scheduler = &Scheduler{
		infra:      newTestInfra(t, client),
		mainDB:     mainDB,
		tenantDBs:  tenantDBs,
		s3Client:   client,
		bucketName: "bucket",
	}
	return fixture
}

func TestRecoverStaleAccountConversionsSkipsConversionWhoseVersionsCannotBeRead(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	ctxWithIncomplete := enttenantschema.WithUnfinishedUploads(ctx)
	mainDB := newTestMainDB(t)
	owner := createTestAccount(t, mainDB)
	now := time.Now()
	healthy := newTestTenantDB(t)
	broken := newNamedTestTenantDB(t, "scheduler-broken-tenant-test")
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(healthyTenantID, healthy)
	tenantDBs.Store(brokenTenantID, broken)

	// processed first because it is older
	brokenTmpFile := createClaimedTemporaryFile(
		t,
		ctx,
		mainDB,
		owner.ID,
		"broken-token",
		now.Add(-3*time.Hour),
	)
	brokenTmpFile = brokenTmpFile.Update().SetPersistenceTenantID(brokenTenantID).SaveX(ctx)
	brokenStoredFile := broken.ReadWriteConn.StoredFile.Create().
		SetFilename("unfinished.pdf").
		SetSize(0).
		SetSizeInStorage(0).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("unfinished.pdf").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("unfinished.pdf").
		SetSourceTemporaryFilePublicID(entx.NewCIText(brokenTmpFile.PublicID.String())).
		SetSourceConversionClaimToken("broken-token").
		SetUploadStartedAt(now.Add(-3 * time.Hour)).
		SaveX(ctx)
	dropTestTable(t, broken, "file_versions")

	healthyTmpFile := createClaimedTemporaryFile(
		t,
		ctx,
		mainDB,
		owner.ID,
		"healthy-token",
		now.Add(-2*time.Hour),
	)
	healthy.ReadWriteConn.StoredFile.Create().
		SetFilename("done.pdf").
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("done.pdf").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("done.pdf").
		SetSourceTemporaryFilePublicID(entx.NewCIText(healthyTmpFile.PublicID.String())).
		SetSourceConversionClaimToken("healthy-token").
		SetUploadSucceededAt(now).
		SaveX(ctx)

	scheduler := &Scheduler{
		mainDB:    mainDB,
		tenantDBs: tenantDBs,
		infra:     newEmptyTestObjectStoreInfra(t),
	}
	runWithoutPanic(t, func() { scheduler.recoverStaleAccountConversions(ctx) })

	healthyTmpFile = mainDB.ReadOnlyConn.TemporaryFile.GetX(ctx, healthyTmpFile.ID)
	if healthyTmpFile.ConvertedToStoredFileAt == nil {
		t.Fatal("conversion of healthy tenant was not completed")
	}
	brokenTmpFile = mainDB.ReadOnlyConn.TemporaryFile.GetX(ctx, brokenTmpFile.ID)
	if brokenTmpFile.ConvertedToStoredFileAt != nil || brokenTmpFile.PersistenceTenantID == nil {
		t.Fatalf("conversion with unreadable versions was resolved: %#v", brokenTmpFile)
	}
	_, err := broken.ReadOnlyConn.StoredFile.Get(ctxWithIncomplete, brokenStoredFile.ID)
	if err != nil {
		t.Fatalf("stored file with unreadable versions was removed: %v", err)
	}
}

func runWithoutPanic(t *testing.T, step func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("step panicked: %v\n%s", r, debug.Stack())
		}
	}()
	step()
}

func newClosedTestTenantDB(t *testing.T) *sqlx.TenantDB {
	t.Helper()
	tenantDB := newNamedTestTenantDB(t, "scheduler-broken-tenant-test")
	if err := tenantDB.ReadWriteConn.Close(); err != nil {
		t.Fatal(err)
	}
	return tenantDB
}

func newTestTenantDBWithoutTable(t *testing.T, table string) *sqlx.TenantDB {
	t.Helper()
	tenantDB := newNamedTestTenantDB(t, "scheduler-broken-tenant-test")
	dropTestTable(t, tenantDB, table)
	return tenantDB
}

func dropTestTable(t *testing.T, tenantDB *sqlx.TenantDB, table string) {
	t.Helper()
	_, err := tenantDB.ReadWriteConn.ExecContext(context.Background(), "DROP TABLE "+table)
	if err != nil {
		t.Fatal(err)
	}
}

func newClosedTestMainDB(t *testing.T) *sqlx.MainDB {
	t.Helper()
	mainDB := newTestMainDB(t)
	if err := mainDB.ReadWriteConn.Close(); err != nil {
		t.Fatal(err)
	}
	return mainDB
}

func TestApplyOCRPendingFilesContinueWhenCurrentVersionCannotBeLoaded(t *testing.T) {
	testCases := []struct {
		name        string
		pendingFile func(
			scheduler *Scheduler,
			ctx context.Context,
			tenantDB *sqlx.TenantDB,
			fileToProcess *enttenant.File,
		) bool
	}{
		{
			name: "Tika",
			pendingFile: func(
				scheduler *Scheduler,
				ctx context.Context,
				tenantDB *sqlx.TenantDB,
				fileToProcess *enttenant.File,
			) bool {
				return scheduler.applyOCRPendingFile(ctx, tenantDB, nil, fileToProcess)
			},
		},
		{
			name: "Xberg markdown",
			pendingFile: func(
				scheduler *Scheduler,
				ctx context.Context,
				tenantDB *sqlx.TenantDB,
				fileToProcess *enttenant.File,
			) bool {
				return scheduler.applyOCRMarkdownPendingFile(ctx, tenantDB, nil, fileToProcess)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
			tenantDB := newNamedTestTenantDB(t, "scheduler-broken-tenant-test")
			space := tenantDB.ReadWriteConn.Space.Create().SetID(1).SetName("Space").SaveX(ctx)
			source := createPreviewSource(t, ctx, tenantDB, space.ID, "a.pdf", "application/pdf")
			fileToProcess := source.QueryFileVersions().QueryFile().OnlyX(ctx)
			if err := tenantDB.ReadWriteConn.Close(); err != nil {
				t.Fatal(err)
			}

			var canContinue bool
			runWithoutPanic(t, func() {
				canContinue = testCase.pendingFile(&Scheduler{}, ctx, tenantDB, fileToProcess)
			})

			if !canContinue {
				t.Fatal("processing did not continue with the next pending file")
			}
		})
	}
}

// A failing initialization leaves the tenant pending for the next pass.
func TestInitializePendingTenantsLeavesTenantPendingOnDatabaseError(t *testing.T) {
	testCases := []struct {
		name string
		// prepare breaks the initialization of tenant 1; scheduler already initialized it once
		// if isInitializedBefore is set
		isInitializedBefore bool
		prepare             func(t *testing.T, ctx context.Context, scheduler *Scheduler)
	}{
		{
			name: "accounts",
			prepare: func(t *testing.T, ctx context.Context, scheduler *Scheduler) {
				execMainDB(t, scheduler.mainDB, "DROP TABLE tenant_account_assignments")
			},
		},
		{
			name:                "existing users",
			isInitializedBefore: true,
			prepare: func(t *testing.T, ctx context.Context, scheduler *Scheduler) {
				tenantDB, _ := scheduler.tenantDBs.Load(1)
				dropTestTable(t, tenantDB, "users")
			},
		},
		{
			name:                "user creation",
			isInitializedBefore: true,
			prepare: func(t *testing.T, ctx context.Context, scheduler *Scheduler) {
				tenantDB, _ := scheduler.tenantDBs.Load(1)
				_, err := tenantDB.ReadWriteConn.ExecContext(
					ctx,
					"CREATE TRIGGER block_users BEFORE INSERT ON users "+
						"BEGIN SELECT RAISE(ABORT, 'blocked'); END",
				)
				if err != nil {
					t.Fatal(err)
				}
				accountx := createTestAccountWithEmail(t, scheduler.mainDB, "late@example.com")
				assignTestAccount(t, ctx, scheduler.mainDB, accountx.ID)
			},
		},
		{
			name: "tenant update",
			prepare: func(t *testing.T, ctx context.Context, scheduler *Scheduler) {
				execMainDB(
					t,
					scheduler.mainDB,
					"CREATE TRIGGER block_tenants BEFORE UPDATE ON tenants "+
						"BEGIN SELECT RAISE(ABORT, 'blocked'); END",
				)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
			mainDB := newTestMainDB(t)
			createTestTenant(t, mainDB, 1, time.Now())
			accountx := createTestAccount(t, mainDB)
			assignTestAccount(t, ctx, mainDB, accountx.ID)
			scheduler := newTenantInitializationScheduler(t, mainDB)
			metaPath := t.TempDir()
			migrationsTenantFS, err := migrate.NewMigrationsTenantFS()
			if err != nil {
				t.Fatal(err)
			}
			initialize := func() int {
				return scheduler.initializePendingTenants(ctx, false, metaPath, migrationsTenantFS)
			}
			if testCase.isInitializedBefore {
				if initialize() != 1 {
					t.Fatal("tenant was not initialized before")
				}
				// as if the earlier attempt was interrupted before the tenant was marked
				mainDB.ReadWriteConn.Tenant.UpdateOneID(1).ClearInitializedAt().ExecX(ctx)
			}
			testCase.prepare(t, ctx, scheduler)

			var initialized int
			runWithoutPanic(t, func() { initialized = initialize() })

			if initialized != 0 {
				t.Fatalf("initialized tenants = %d, want 0", initialized)
			}
			if tenantx := mainDB.ReadOnlyConn.Tenant.GetX(ctx, 1); tenantx.InitializedAt != nil {
				t.Fatal("tenant was marked as initialized")
			}
		})
	}
}

func TestSendPendingMailsPausesOnDatabaseError(t *testing.T) {
	testCases := []struct {
		name   string
		mainDB func(t *testing.T) *sqlx.MainDB
	}{
		{
			name:   "system config",
			mainDB: newClosedTestMainDB,
		},
		{
			name: "mails",
			mainDB: func(t *testing.T) *sqlx.MainDB {
				mainDB := newTestMainDB(t)
				createTestMailerConfig(t, mainDB)
				execMainDB(t, mainDB, "DROP TABLE mails")
				return mainDB
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			scheduler := &Scheduler{mainDB: testCase.mainDB(t)}

			var pause time.Duration
			runWithoutPanic(t, func() { pause = scheduler.sendPendingMails() })

			if pause != sendMailsErrorInterval {
				t.Fatalf("pause = %v, want %v", pause, sendMailsErrorInterval)
			}
		})
	}
}

func TestSendPendingMailsContinuesAfterMailWithoutReceiver(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	createTestMailerConfig(t, mainDB)
	now := time.Now()
	deletedReceiver := createTestAccountWithEmail(t, mainDB, "deleted@example.com")
	receiver := createTestAccountWithEmail(t, mainDB, "receiver@example.com")
	createMail := func(receiverID int64, lastTriedAt time.Time) *entmain.Mail {
		return mainDB.ReadWriteConn.Mail.Create().
			SetSubject("Subject").
			SetBody("Body").
			SetReceiverID(receiverID).
			SetLastTriedAt(lastTriedAt).
			SaveX(ctx)
	}
	// processed first because it was tried more recently
	createMail(deletedReceiver.ID, now.Add(-2*time.Hour))
	nextMail := createMail(receiver.ID, now.Add(-3*time.Hour))
	deletedReceiver.Update().SetDeletedAt(now).ExecX(ctx)

	scheduler := &Scheduler{mainDB: mainDB}
	runWithoutPanic(t, func() { scheduler.sendPendingMails() })

	// sending fails without SMTP server, but the attempt is counted
	nextMail = mainDB.ReadOnlyConn.Mail.GetX(ctx, nextMail.ID)
	if nextMail.RetryCount != 1 {
		t.Fatalf("retry count of next mail = %d, want 1", nextMail.RetryCount)
	}
}

func TestDeleteExpiredSessionsReturnsDatabaseError(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	scheduler := &Scheduler{mainDB: newClosedTestMainDB(t)}

	var err error
	runWithoutPanic(t, func() { err = scheduler.deleteExpiredSessions(ctx) })

	if err == nil {
		t.Fatal("database error was not returned")
	}
}

func execMainDB(t *testing.T, mainDB *sqlx.MainDB, statement string) {
	t.Helper()
	if _, err := mainDB.ReadWriteConn.ExecContext(context.Background(), statement); err != nil {
		t.Fatal(err)
	}
}

func assignTestAccount(t *testing.T, ctx context.Context, mainDB *sqlx.MainDB, accountID int64) {
	t.Helper()
	mainDB.ReadWriteConn.TenantAccountAssignment.Create().
		SetTenantID(1).
		SetAccountID(accountID).
		SetRole(tenantrole.Owner).
		SaveX(ctx)
}

// createTestMailerConfig points the mailer at a local port without SMTP server.
func createTestMailerConfig(t *testing.T, mainDB *sqlx.MainDB) {
	t.Helper()
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	previousIdentity := encryptor.NilableX25519MainIdentity
	encryptor.NilableX25519MainIdentity = identity
	t.Cleanup(func() { encryptor.NilableX25519MainIdentity = previousIdentity })

	mainDB.ReadWriteConn.SystemConfig.Create().
		SetX25519Identity([]byte(identity.String())).
		SetIsIdentityEncryptedWithPassphrase(false).
		SetS3Endpoint("http://localhost").
		SetS3AccessKeyID("access-key").
		SetS3SecretAccessKey(entx.NewEncryptedString("secret")).
		SetS3BucketName("bucket").
		SetTLSEnableAutocert(false).
		SetTLSCertFilepath("").
		SetTLSPrivateKeyFilepath("").
		SetTLSAutocertEmail("").
		SetTLSAutocertHosts([]string{}).
		SetMailerHost("127.0.0.1").
		SetMailerPort(1).
		SetMailerFrom("scheduler@example.com").
		SaveX(context.Background())
}
