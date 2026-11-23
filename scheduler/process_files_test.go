package scheduler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/common/tenantdbs"
	"github.com/simpledms/simpledms/db/entmain"
	entmaintest "github.com/simpledms/simpledms/db/entmain/enttest"
	entmainschema "github.com/simpledms/simpledms/db/entmain/schema"
	"github.com/simpledms/simpledms/db/enttenant"
	enttenanttest "github.com/simpledms/simpledms/db/enttenant/enttest"
	privacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	enttenantschema "github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/main/common/country"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/model/main/common/mainrole"
	"github.com/simpledms/simpledms/model/main/common/plan"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
	previewmodel "github.com/simpledms/simpledms/model/tenant/previewconversion"
	webdavresourcemodel "github.com/simpledms/simpledms/model/tenant/webdavresource"
	"github.com/simpledms/simpledms/pathx"
	"github.com/simpledms/simpledms/util/accountutil"
)

func TestDeleteProcessedTempFilesDeletesOnlyAfterGracePeriod(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, tenantDB)

	now := time.Now()
	oldFile := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename("old.pdf").
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("old.pdf").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("old.pdf").
		SetUploadSucceededAt(now).
		SetCopiedToFinalDestinationAt(now.Add(-6 * time.Minute)).
		SaveX(ctx)

	recentFile := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename("recent.pdf").
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("recent.pdf").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("recent.pdf").
		SetUploadSucceededAt(now).
		SetCopiedToFinalDestinationAt(now.Add(-4 * time.Minute)).
		SaveX(ctx)

	alreadyDeletedAt := now.Add(-2 * time.Minute)
	alreadyDeletedFile := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename("already-deleted.pdf").
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("already-deleted.pdf").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("already-deleted.pdf").
		SetUploadSucceededAt(now).
		SetCopiedToFinalDestinationAt(now.Add(-6 * time.Minute)).
		SetDeletedTemporaryFileAt(alreadyDeletedAt).
		SaveX(ctx)

	qq := &Scheduler{
		tenantDBs: tenantDBs,
	}

	deletionThreshold := time.Now().Add(-5 * time.Minute)
	filesToDelete, err := qq.processedTempFilesToDelete(
		ctx,
		tenantDB,
		deletionThreshold,
		defaultSchedulerBatchSize,
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(filesToDelete) != 1 {
		t.Fatalf("expected 1 stored file to be eligible for temp deletion, got %d", len(filesToDelete))
	}
	if filesToDelete[0].ID != oldFile.ID {
		t.Fatalf("expected old file %d to be eligible, got %d", oldFile.ID, filesToDelete[0].ID)
	}

	recentFile = tenantDB.ReadWriteConn.StoredFile.GetX(ctx, recentFile.ID)
	if recentFile.DeletedTemporaryFileAt != nil {
		t.Fatal("expected recent file temp object to stay marked as not deleted")
	}

	alreadyDeletedFile = tenantDB.ReadWriteConn.StoredFile.GetX(ctx, alreadyDeletedFile.ID)
	if alreadyDeletedFile.DeletedTemporaryFileAt == nil || !alreadyDeletedFile.DeletedTemporaryFileAt.Equal(alreadyDeletedAt) {
		t.Fatal("expected already deleted file timestamp to stay unchanged")
	}
}

func TestDeleteProcessedTempFilesMarksMissingObjectsAndAdvancesQueue(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, tenantDB)
	now := time.Now()
	prefix := pathx.S3TemporaryStoragePrefix("tenant-public")

	for i := range defaultSchedulerBatchSize + 1 {
		filex := createStoredFileWithTempObject(
			t,
			ctx,
			tenantDB,
			prefix,
			fmt.Sprintf("missing-%d.pdf", i),
		)
		filex.Update().
			SetUploadSucceededAt(now).
			SetCopiedToFinalDestinationAt(now.Add(-6 * time.Minute)).
			ExecX(ctx)
	}

	scheduler := &Scheduler{
		tenantDBs: tenantDBs,
		infra:     newEmptyTestObjectStoreInfra(t),
	}
	scheduler.deleteProcessedTempFiles(ctx)

	remaining, err := scheduler.processedTempFilesToDelete(
		ctx,
		tenantDB,
		now.Add(-5*time.Minute),
		defaultSchedulerBatchSize+1,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 {
		t.Fatalf("remaining files after first batch = %d, want 1", len(remaining))
	}

	scheduler.deleteProcessedTempFiles(ctx)
	remaining, err = scheduler.processedTempFilesToDelete(
		ctx,
		tenantDB,
		now.Add(-5*time.Minute),
		defaultSchedulerBatchSize+1,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("remaining files after second batch = %d, want 0", len(remaining))
	}
}

func TestDiscoverPreviewConversionsIncludesLegacyFinalFiles(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	space := tenantDB.ReadWriteConn.Space.Create().
		SetID(1).
		SetName("Test Space").
		SaveX(ctx)

	filex := tenantDB.ReadWriteConn.File.Create().
		SetSpaceID(space.ID).
		SetName("legacy.html").
		SetIsDirectory(false).
		SetIndexedAt(time.Now()).
		SaveX(ctx)

	storedFile := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename("legacy.html").
		SetSize(10).
		SetSizeInStorage(10).
		SetMimeType("text/html").
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("legacy.html").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("legacy.html").
		SetCopiedToFinalDestinationAt(time.Now()).
		SaveX(ctx)

	_, err := tenantDB.ReadWriteConn.ExecContext(
		ctx,
		"UPDATE stored_files SET upload_started_at = NULL, upload_succeeded_at = NULL WHERE id = ?",
		storedFile.ID,
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = tenantDB.ReadWriteConn.FileVersion.Create().
		SetFileID(filex.ID).
		SetStoredFileID(storedFile.ID).
		SetVersionNumber(1).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	newTestScheduler(t, newTestMainDB(t), newTestTenantDBs(tenantDB)).
		discoverPreviewConversions(ctx, tenantDB)

	conversion, err := tenantDB.ReadOnlyConn.PreviewConversion.Query().Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if conversion.SourceStoredFileID != storedFile.ID {
		t.Fatalf("expected conversion for stored file %d, got %d", storedFile.ID, conversion.SourceStoredFileID)
	}
}

func TestDiscoverPreviewConversionsSkipsPastIneligibleBatch(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	space := tenantDB.ReadWriteConn.Space.Create().SetID(1).SetName("Test Space").SaveX(ctx)
	filex := tenantDB.ReadWriteConn.File.Create().
		SetSpaceID(space.ID).
		SetName("versions").
		SetIsDirectory(false).
		SetIndexedAt(time.Now()).
		SaveX(ctx)

	for i := range defaultSchedulerBatchSize {
		createPreviewVersion(t, ctx, tenantDB, filex.ID, i+1, fmt.Sprintf("image-%d.png", i), "image/png")
	}
	eligible := createPreviewVersion(
		t,
		ctx,
		tenantDB,
		filex.ID,
		defaultSchedulerBatchSize+1,
		"README.md",
		"text/plain; charset=utf-8",
	)
	if _, isEligible := previewmodel.Classify(eligible.MimeType, eligible.Filename, false); !isEligible {
		t.Fatal("test source should be eligible")
	}
	scheduler := newTestScheduler(t, newTestMainDB(t), newTestTenantDBs(tenantDB))
	scheduler.discoverPreviewConversions(ctx, tenantDB)
	scheduler.discoverPreviewConversions(ctx, tenantDB)

	conversion := tenantDB.ReadOnlyConn.PreviewConversion.Query().OnlyX(ctx)
	if conversion.SourceStoredFileID != eligible.ID {
		t.Fatalf("conversion source = %d, want %d", conversion.SourceStoredFileID, eligible.ID)
	}
}

func TestRecoverInvalidReadyPreviewConversions(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	space := tenantDB.ReadWriteConn.Space.Create().SetID(1).SetName("Test Space").SaveX(ctx)
	source := createPreviewSource(t, ctx, tenantDB, space.ID, "README.md", "text/markdown")

	t.Run("missing artifact is queued again", func(t *testing.T) {
		conversion := tenantDB.ReadWriteConn.PreviewConversion.Create().
			SetSourceID(source.ID).
			SetStatus(previewmodel.Ready).
			SetRetryCount(3).
			SetLastAttemptedAt(time.Now()).
			SaveX(ctx)

		(&Scheduler{}).recoverInvalidReadyPreviewConversions(ctx, tenantDB)

		conversion = tenantDB.ReadOnlyConn.PreviewConversion.GetX(ctx, conversion.ID)
		if conversion.Status != previewmodel.Pending || conversion.PreviewStoredFileID != nil || conversion.RetryCount != 0 {
			t.Fatalf("invalid ready conversion was not queued again: %#v", conversion)
		}
		tenantDB.ReadWriteConn.PreviewConversion.DeleteOneID(conversion.ID).ExecX(ctx)
	})

	t.Run("non-final artifact returns to processing", func(t *testing.T) {
		preview := tenantDB.ReadWriteConn.StoredFile.Create().
			SetFilename("README.pdf").
			SetSize(10).
			SetSizeInStorage(10).
			SetMimeType("application/pdf").
			SetStorageType(storagetype.S3).
			SetStoragePath("tenant/final").
			SetStorageFilename("README.pdf").
			SetTemporaryStoragePath("tenant/tmp").
			SetTemporaryStorageFilename("README.pdf").
			SetUploadSucceededAt(time.Now()).
			SaveX(ctx)
		conversion := tenantDB.ReadWriteConn.PreviewConversion.Create().
			SetSourceID(source.ID).
			SetPreviewID(preview.ID).
			SetStatus(previewmodel.Ready).
			SaveX(ctx)
		if conversion.PreviewStoredFileID == nil {
			t.Fatal("preview conversion was created without its artifact")
		}
		if _, err := tenantDB.ReadOnlyConn.StoredFile.Get(ctx, preview.ID); err != nil {
			t.Fatalf("preview artifact is not readable: %v", err)
		}

		(&Scheduler{}).recoverInvalidReadyPreviewConversions(ctx, tenantDB)

		conversion = tenantDB.ReadOnlyConn.PreviewConversion.GetX(ctx, conversion.ID)
		if conversion.Status != previewmodel.Processing || conversion.PreviewStoredFileID == nil || conversion.ProcessingStartedAt == nil {
			t.Fatalf("invalid ready conversion did not return to processing: %#v", conversion)
		}
	})
}

func createPreviewSource(
	t *testing.T,
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	spaceID int64,
	filename string,
	mimeType string,
) *enttenant.StoredFile {
	t.Helper()
	filex := tenantDB.ReadWriteConn.File.Create().
		SetSpaceID(spaceID).
		SetName(filename).
		SetIsDirectory(false).
		SetIndexedAt(time.Now()).
		SaveX(ctx)
	return createPreviewVersion(t, ctx, tenantDB, filex.ID, 1, filename, mimeType)
}

func createPreviewVersion(
	t *testing.T,
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	fileID int64,
	versionNumber int,
	filename string,
	mimeType string,
) *enttenant.StoredFile {
	t.Helper()
	storedFile := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename(filename).
		SetSize(10).
		SetSizeInStorage(10).
		SetMimeType(mimeType).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename(filename).
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename(filename).
		SetUploadSucceededAt(time.Now()).
		SetCopiedToFinalDestinationAt(time.Now()).
		SaveX(ctx)
	tenantDB.ReadWriteConn.FileVersion.Create().
		SetFileID(fileID).
		SetStoredFileID(storedFile.ID).
		SetVersionNumber(versionNumber).
		SaveX(ctx)
	return storedFile
}

func TestDeleteTempAccountFilesDeletesOnlyExpiredUnconvertedFiles(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)

	owner := createTestAccount(t, mainDB)
	now := time.Now()

	expiredFile := mainDB.ReadWriteConn.TemporaryFile.Create().
		SetOwnerID(owner.ID).
		SetFilename("expired.pdf").
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("account/tmp").
		SetStorageFilename("expired.pdf").
		SetUploadToken("expired-token").
		SetUploadSucceededAt(now).
		SetExpiresAt(now.Add(-1 * time.Minute)).
		SaveX(ctx)

	activeFile := mainDB.ReadWriteConn.TemporaryFile.Create().
		SetOwnerID(owner.ID).
		SetFilename("active.pdf").
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("account/tmp").
		SetStorageFilename("active.pdf").
		SetUploadToken("active-token").
		SetUploadSucceededAt(now).
		SetExpiresAt(now.Add(1 * time.Minute)).
		SaveX(ctx)

	convertedFile := mainDB.ReadWriteConn.TemporaryFile.Create().
		SetOwnerID(owner.ID).
		SetFilename("converted.pdf").
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("account/tmp").
		SetStorageFilename("converted.pdf").
		SetUploadToken("converted-token").
		SetUploadSucceededAt(now).
		SetExpiresAt(now.Add(-1 * time.Minute)).
		SetConvertedToStoredFileAt(now).
		SaveX(ctx)

	qq := &Scheduler{
		mainDB: mainDB,
	}

	filesToDelete, err := qq.tempAccountFilesToDelete(ctx, time.Now(), defaultSchedulerBatchSize)
	if err != nil {
		t.Fatal(err)
	}
	if len(filesToDelete) != 1 {
		t.Fatalf("expected 1 temporary file to be eligible for deletion, got %d", len(filesToDelete))
	}
	if filesToDelete[0].ID != expiredFile.ID {
		t.Fatalf("expected expired temporary file %d to be eligible, got %d", expiredFile.ID, filesToDelete[0].ID)
	}

	activeFile = mainDB.ReadWriteConn.TemporaryFile.GetX(ctx, activeFile.ID)
	if !activeFile.DeletedAt.IsZero() {
		t.Fatal("expected active temporary file to remain undeleted")
	}

	convertedFile = mainDB.ReadWriteConn.TemporaryFile.GetX(ctx, convertedFile.ID)
	if !convertedFile.DeletedAt.IsZero() {
		t.Fatal("expected converted temporary file to remain undeleted")
	}
}

func TestDeleteTempAccountFilesMarksMissingFailedUploadDeleted(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	owner := createTestAccount(t, mainDB)
	now := time.Now()
	failedFile := mainDB.ReadWriteConn.TemporaryFile.Create().
		SetOwnerID(owner.ID).
		SetFilename("failed.pdf").
		SetSize(0).
		SetSizeInStorage(0).
		SetStorageType(storagetype.S3).
		SetStoragePath(pathx.S3TemporaryAccountStoragePrefix(owner.PublicID.String())).
		SetStorageFilename("failed.pdf").
		SetUploadToken("failed-token").
		SetUploadStartedAt(now.Add(-time.Hour)).
		SetUploadFailedAt(now.Add(-time.Hour)).
		SetExpiresAt(now.Add(-time.Minute)).
		SaveX(ctx)

	scheduler := &Scheduler{
		mainDB: mainDB,
		infra:  newEmptyTestObjectStoreInfra(t),
	}
	files, err := scheduler.tempAccountFilesToDelete(ctx, now, defaultSchedulerBatchSize)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].ID != failedFile.ID {
		t.Fatalf("expired failed upload was not selected: %#v", files)
	}

	scheduler.deleteTempAccountFiles(ctx)
	failedFile = mainDB.ReadOnlyConn.TemporaryFile.GetX(
		entmainschema.SkipSoftDelete(entmainschema.WithUnfinishedUploads(ctx)),
		failedFile.ID,
	)
	if failedFile.DeletedAt.IsZero() {
		t.Fatal("missing failed upload object was not marked deleted")
	}
}

func TestStaleAccountConversionsOnlySelectsNoProgressForOneHour(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	owner := createTestAccount(t, mainDB)
	now := time.Now()

	stale := createClaimedTemporaryFile(t, ctx, mainDB, owner.ID, "stale-token", now.Add(-2*time.Hour))
	createClaimedTemporaryFile(t, ctx, mainDB, owner.ID, "recent-token", now.Add(-30*time.Minute))

	scheduler := &Scheduler{mainDB: mainDB}
	files, err := scheduler.staleAccountConversions(ctx, now, defaultSchedulerBatchSize)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].ID != stale.ID {
		t.Fatalf("expected only stale conversion %d, got %#v", stale.ID, files)
	}
}

func TestLiveTemporaryObjectNamesProtectsKnownWorkflows(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(42, tenantDB)
	owner := createTestAccount(t, mainDB)
	now := time.Now()
	accountPrefix := pathx.S3TemporaryAccountStoragePrefix(owner.PublicID.String())
	tenantPrefix := pathx.S3TemporaryStoragePrefix("tenant-public")

	activeAccount := createTemporaryFileWithObject(
		t,
		ctx,
		mainDB,
		owner.ID,
		accountPrefix,
		"active.pdf",
	)
	convertedAccount := createTemporaryFileWithObject(
		t,
		ctx,
		mainDB,
		owner.ID,
		accountPrefix,
		"converted.pdf",
	)
	convertedAccount.Update().SetConvertedToStoredFileAt(now).ExecX(ctx)
	deletedAccount := createTemporaryFileWithObject(
		t,
		ctx,
		mainDB,
		owner.ID,
		accountPrefix,
		"deleted.pdf",
	)
	deletedAccount.Update().SetDeletedAt(now).ExecX(ctx)

	uploadingTenant := createStoredFileWithTempObject(t, ctx, tenantDB, tenantPrefix, "uploading.pdf")
	successfulTenant := createStoredFileWithTempObject(t, ctx, tenantDB, tenantPrefix, "successful.pdf")
	successfulTenant.Update().SetUploadSucceededAt(now).ExecX(ctx)
	copiedTenant := createStoredFileWithTempObject(t, ctx, tenantDB, tenantPrefix, "copied.pdf")
	copiedTenant.Update().SetUploadSucceededAt(now).SetCopiedToFinalDestinationAt(now).ExecX(ctx)
	deletedTenant := createStoredFileWithTempObject(t, ctx, tenantDB, tenantPrefix, "deleted.pdf")
	deletedTenant.Update().SetDeletedTemporaryFileAt(now).ExecX(ctx)

	live, ok := (&Scheduler{mainDB: mainDB, tenantDBs: tenantDBs}).liveTemporaryObjectNames(ctx)
	if !ok {
		t.Fatal("live temporary objects could not be loaded")
	}
	assertLiveObject(t, live, accountPrefix+"/"+activeAccount.StorageFilename, true)
	assertLiveObject(t, live, accountPrefix+"/"+convertedAccount.StorageFilename, false)
	assertLiveObject(t, live, accountPrefix+"/"+deletedAccount.StorageFilename, false)
	assertLiveObject(t, live, tenantPrefix+"/"+uploadingTenant.TemporaryStorageFilename, true)
	assertLiveObject(t, live, tenantPrefix+"/"+successfulTenant.TemporaryStorageFilename, true)
	assertLiveObject(t, live, tenantPrefix+"/"+copiedTenant.TemporaryStorageFilename, true)
	assertLiveObject(t, live, tenantPrefix+"/"+deletedTenant.TemporaryStorageFilename, false)
}

func TestKnownTemporaryObjectPrefixesAreTemporaryOnly(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	owner := createTestAccount(t, mainDB)
	now := time.Now()
	tenantx := mainDB.ReadWriteConn.Tenant.Create().
		SetID(42).
		SetName("Tenant").
		SetCountry(country.Unknown).
		SetPlan(plan.Unknown).
		SetTermsOfServiceAccepted(now).
		SetPrivacyPolicyAccepted(now).
		SaveX(ctx)
	tenantDBs.Store(tenantx.ID, tenantDB)

	scheduler := &Scheduler{mainDB: mainDB, tenantDBs: tenantDBs}
	prefixes, ok := scheduler.knownTemporaryObjectPrefixes(ctx)
	if !ok {
		t.Fatal("temporary object prefixes could not be loaded")
	}
	assertStringSliceContains(t, prefixes, pathx.S3TemporaryAccountStoragePrefix(owner.PublicID.String()))
	assertStringSliceContains(t, prefixes, pathx.S3TemporaryStoragePrefix(tenantx.PublicID.String()))
	for _, prefix := range prefixes {
		if !isKnownTemporaryPrefix(prefix) {
			t.Fatalf("listed non-temporary prefix %q", prefix)
		}
	}

	if isKnownTemporaryPrefix(pathx.S3StoragePrefix(tenantx.PublicID.String())) {
		t.Fatal("final tenant prefix must never be treated as temporary")
	}
	if objectNameUnderPrefix(pathx.S3TemporaryStoragePrefix(tenantx.PublicID.String())+"x/file", pathx.S3TemporaryStoragePrefix(tenantx.PublicID.String())) {
		t.Fatal("prefix check matched sibling prefix")
	}
}

func TestRecoverStaleAccountConversionMarksMainWhenTenantSucceeded(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(42, tenantDB)
	owner := createTestAccount(t, mainDB)
	now := time.Now()
	tmpFile := createClaimedTemporaryFile(t, ctx, mainDB, owner.ID, "old-token", now.Add(-2*time.Hour))

	space := tenantDB.ReadWriteConn.Space.Create().SetID(1).SetName("Inbox").SaveX(ctx)
	filex := tenantDB.ReadWriteConn.File.Create().
		SetSpaceID(space.ID).
		SetName("done.pdf").
		SetIsDirectory(false).
		SetIndexedAt(now).
		SaveX(ctx)
	storedFilex := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename("done.pdf").
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("done.pdf").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("done.pdf").
		SetSourceTemporaryFilePublicID(entx.NewCIText(tmpFile.PublicID.String())).
		SetSourceConversionClaimToken("old-token").
		SetUploadSucceededAt(now).
		SaveX(ctx)
	tenantDB.ReadWriteConn.FileVersion.Create().
		SetFileID(filex.ID).
		SetStoredFileID(storedFilex.ID).
		SetVersionNumber(1).
		SaveX(ctx)

	(&Scheduler{mainDB: mainDB, tenantDBs: tenantDBs}).recoverStaleAccountConversions(ctx)

	tmpFile = mainDB.ReadOnlyConn.TemporaryFile.GetX(ctx, tmpFile.ID)
	if tmpFile.ConvertedToStoredFileAt == nil || tmpFile.PersistenceClaimToken != nil {
		t.Fatalf("main conversion marker was not repaired: %#v", tmpFile)
	}
	if tenantDB.ReadOnlyConn.File.Query().CountX(ctx) != 1 {
		t.Fatal("recovery created a duplicate tenant file")
	}
}

func TestRecoverStaleAccountConversionDoesNotCleanReplacementToken(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(42, tenantDB)
	owner := createTestAccount(t, mainDB)
	now := time.Now()
	tmpFile := createClaimedTemporaryFile(t, ctx, mainDB, owner.ID, "old-token", now.Add(-2*time.Hour))
	storedFilex := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename("replacement.pdf").
		SetSize(0).
		SetSizeInStorage(0).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("replacement.pdf").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("replacement.pdf").
		SetSourceTemporaryFilePublicID(entx.NewCIText(tmpFile.PublicID.String())).
		SetSourceConversionClaimToken("new-token").
		SetUploadStartedAt(now).
		SaveX(ctx)

	(&Scheduler{mainDB: mainDB, tenantDBs: tenantDBs}).recoverStaleAccountConversions(ctx)

	if _, err := tenantDB.ReadOnlyConn.StoredFile.Get(enttenantschema.WithUnfinishedUploads(ctx), storedFilex.ID); err != nil {
		t.Fatalf("replacement tenant row was cleaned by stale token: %v", err)
	}
	tmpFile = mainDB.ReadOnlyConn.TemporaryFile.GetX(ctx, tmpFile.ID)
	if tmpFile.PersistenceClaimToken == nil || tmpFile.PersistenceTenantID == nil {
		t.Fatalf("replacement tenant row lost its pinned main claim: %#v", tmpFile)
	}
}

func TestRecoverStaleAccountConversionKeepsClaimWhenTenantDBUnavailable(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	owner := createTestAccount(t, mainDB)
	tmpFile := createClaimedTemporaryFile(
		t,
		ctx,
		mainDB,
		owner.ID,
		"old-token",
		time.Now().Add(-2*time.Hour),
	)

	(&Scheduler{mainDB: mainDB, tenantDBs: tenantdbs.NewTenantDBs(nil)}).
		recoverStaleAccountConversions(ctx)

	tmpFile = mainDB.ReadOnlyConn.TemporaryFile.GetX(ctx, tmpFile.ID)
	if tmpFile.PersistenceClaimToken == nil || tmpFile.PersistenceTenantID == nil {
		t.Fatalf("missing tenant database released pinned conversion: %#v", tmpFile)
	}
	if *tmpFile.PersistenceTenantID != 42 || tmpFile.ExpiresAt != nil {
		t.Fatalf("pinned conversion target or expiry changed: %#v", tmpFile)
	}
}

func TestRecoverStaleAccountConversionRemovesUnfinishedStoredFile(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(42, tenantDB)
	owner := createTestAccount(t, mainDB)
	now := time.Now()
	tmpFile := createClaimedTemporaryFile(t, ctx, mainDB, owner.ID, "old-token", now.Add(-2*time.Hour))
	storedFilex := tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename("unfinished.pdf").
		SetSize(0).
		SetSizeInStorage(0).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename("unfinished.pdf").
		SetTemporaryStoragePath("tenant/tmp").
		SetTemporaryStorageFilename("unfinished.pdf").
		SetSourceTemporaryFilePublicID(entx.NewCIText(tmpFile.PublicID.String())).
		SetSourceConversionClaimToken("old-token").
		SetUploadStartedAt(now.Add(-2 * time.Hour)).
		SetUploadLastProgressAt(now.Add(-2 * time.Hour)).
		SaveX(ctx)

	scheduler := &Scheduler{
		mainDB:    mainDB,
		tenantDBs: tenantDBs,
		infra:     newEmptyTestObjectStoreInfra(t),
	}
	scheduler.recoverStaleAccountConversions(ctx)

	ctxWithIncomplete := enttenantschema.WithUnfinishedUploads(ctx)
	if _, err := tenantDB.ReadOnlyConn.StoredFile.Get(ctxWithIncomplete, storedFilex.ID); !enttenant.IsNotFound(err) {
		t.Fatalf("unfinished tenant row was not cleaned: %v", err)
	}
	tmpFile = mainDB.ReadOnlyConn.TemporaryFile.GetX(ctx, tmpFile.ID)
	if tmpFile.PersistenceClaimToken != nil || tmpFile.ExpiresAt == nil {
		t.Fatalf("main conversion claim was not released: %#v", tmpFile)
	}
}

func TestRecoverStaleTenantUploadsFindsUnfinishedStoredFile(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, tenantDB)
	old := time.Now().Add(-2 * time.Hour)
	storedFilex := createStoredFileWithTempObject(t, ctx, tenantDB, "tenant/tmp", "unfinished.pdf")
	storedFilex = storedFilex.Update().SetUploadLastProgressAt(old).SaveX(
		enttenantschema.WithUnfinishedUploads(ctx),
	)

	scheduler := &Scheduler{
		tenantDBs: tenantDBs,
		infra:     newEmptyTestObjectStoreInfra(t),
	}
	scheduler.recoverStaleTenantUploads(ctx)

	storedFilex = tenantDB.ReadOnlyConn.StoredFile.GetX(
		enttenantschema.WithUnfinishedUploads(ctx),
		storedFilex.ID,
	)
	if storedFilex.UploadFailedAt == nil {
		t.Fatal("stale unfinished tenant upload was not claimed for cleanup")
	}
}

func TestRecoverStaleTenantUploadsDeletesTemporaryObjectOnce(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	ctxWithIncomplete := enttenantschema.WithUnfinishedUploads(ctx)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, tenantDB)
	old := time.Now().Add(-2 * time.Hour)
	storedFilex := createStoredFileWithTempObject(t, ctx, tenantDB, "tenant/tmp", "failed.pdf")
	storedFilex.Update().
		SetUploadFailedAt(old).
		SetUploadLastProgressAt(old).
		ExecX(ctxWithIncomplete)

	store, client := newTestObjectStore(t)
	scheduler := &Scheduler{
		tenantDBs: tenantDBs,
		infra:     newTestInfra(t, client),
	}
	scheduler.recoverStaleTenantUploads(ctx)
	scheduler.recoverStaleTenantUploads(ctx)

	if deleted := store.deleted(); len(deleted) != 1 {
		t.Fatalf("temporary object delete requests = %v, want one", deleted)
	}
	storedFilex = tenantDB.ReadOnlyConn.StoredFile.GetX(ctxWithIncomplete, storedFilex.ID)
	if storedFilex.DeletedTemporaryFileAt == nil {
		t.Fatal("deleted temporary object of failed upload was not marked as deleted")
	}
}

func TestTempFilesToCopySkipsFailedCopyUntilRetryDelayPassed(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	now := time.Now()
	failed := createStoredFileWithTempObject(t, ctx, tenantDB, "tenant/tmp", "failed.pdf")
	failed = failed.Update().SetUploadSucceededAt(now).SaveX(ctx)
	pending := createStoredFileWithTempObject(t, ctx, tenantDB, "tenant/tmp", "pending.pdf")
	pending = pending.Update().SetUploadSucceededAt(now).SaveX(ctx)
	scheduler := &Scheduler{}

	scheduler.delayCopyRetry(1, failed.ID, now)

	duringDelay := now.Add(failedCopyRetryDelay - time.Second)
	filesToCopy, err := scheduler.tempFilesToCopy(ctx, 1, tenantDB, duringDelay)
	if err != nil {
		t.Fatal(err)
	}
	if len(filesToCopy) != 1 || filesToCopy[0].ID != pending.ID {
		t.Fatalf("files to copy during retry delay = %v, want only %d",
			storedFileIDs(filesToCopy), pending.ID)
	}
	filesToCopy, err = scheduler.tempFilesToCopy(ctx, 1, tenantDB, now.Add(failedCopyRetryDelay))
	if err != nil {
		t.Fatal(err)
	}
	if len(filesToCopy) != 2 {
		t.Fatalf("files to copy after retry delay = %v, want %d and %d",
			storedFileIDs(filesToCopy), failed.ID, pending.ID)
	}
}

func TestCopyTempFilesToFinalDestSkipsTenantWithoutMainRowAndCopiesOthers(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	now := time.Now()
	tenantx := mainDB.ReadWriteConn.Tenant.Create().
		SetID(42).
		SetName("Tenant").
		SetCountry(country.Unknown).
		SetPlan(plan.Unknown).
		SetTermsOfServiceAccepted(now).
		SetPrivacyPolicyAccepted(now).
		SaveX(ctx)
	tenantDB := newTestTenantDB(t)
	// a deleted tenant whose DB is still registered
	deletedTenantDB := newNamedTestTenantDB(t, "scheduler-deleted-tenant-test")
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(tenantx.ID, tenantDB)
	tenantDBs.Store(43, deletedTenantDB)

	content := []byte("0123456789")
	contentSHA256 := sha256.Sum256(content)
	createUploadedFile := func(db *sqlx.TenantDB) *enttenant.StoredFile {
		return createStoredFileWithTempObject(t, ctx, db, "tenants/tenant/tmp", "file.pdf").
			Update().
			SetStoragePath("tenants/tenant/files").
			SetSizeInStorage(int64(len(content))).
			SetSha256(hex.EncodeToString(contentSHA256[:])).
			SetUploadSucceededAt(now).
			SaveX(ctx)
	}
	storedFilex := createUploadedFile(tenantDB)
	deletedTenantFile := createUploadedFile(deletedTenantDB)

	// every object, including the final one, exists with the expected content, so the copy
	// only has to mark the file as copied
	s3Client := newTestS3Client(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Length", strconv.Itoa(len(content)))
		rw.Header().Set("Last-Modified", now.UTC().Format(http.TimeFormat))
		rw.Header().Set("ETag", `"etag"`)
		_, _ = rw.Write(content)
	})
	fileSystem := filesystem.NewS3FileSystem(
		s3Client,
		"bucket",
		filesystem.NewFileSystem(), //nolint:staticcheck // S3FileSystem requires it.
		false,
		nil,
	)
	scheduler := &Scheduler{
		infra:      common.NewInfra(nil, t.TempDir(), fileSystem, nil, nil, nil),
		mainDB:     mainDB,
		tenantDBs:  tenantDBs,
		s3Client:   s3Client,
		bucketName: "bucket",
	}

	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("copy pass panicked: %v", r)
			}
		}()
		scheduler.copyTempFilesToFinalDest(ctx)
	}()

	storedFilex = tenantDB.ReadOnlyConn.StoredFile.GetX(ctx, storedFilex.ID)
	if storedFilex.CopiedToFinalDestinationAt == nil {
		t.Fatal("file of existing tenant was not copied")
	}
	deletedTenantFile = deletedTenantDB.ReadOnlyConn.StoredFile.GetX(ctx, deletedTenantFile.ID)
	if deletedTenantFile.CopiedToFinalDestinationAt != nil {
		t.Fatal("file of deleted tenant was copied")
	}
}

func TestDeleteProcessedTempFilesContinuesAfterFailedFile(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, tenantDB)
	now := time.Now()

	createCopiedFile := func(filename string, copiedAt time.Time) *enttenant.StoredFile {
		return createStoredFileWithTempObject(t, ctx, tenantDB, "tenants/tenant/tmp", filename).
			Update().
			SetUploadSucceededAt(now).
			SetCopiedToFinalDestinationAt(copiedAt).
			SaveX(ctx)
	}
	// the failing file is processed first
	failing := createCopiedFile("failing.pdf", now.Add(-8*time.Minute))
	others := []*enttenant.StoredFile{
		createCopiedFile("second.pdf", now.Add(-7*time.Minute)),
		createCopiedFile("third.pdf", now.Add(-6*time.Minute)),
	}

	store, client := newTestObjectStore(t)
	store.failDelete = func(key string) bool { return strings.HasSuffix(key, "/failing.pdf") }
	scheduler := &Scheduler{
		tenantDBs: tenantDBs,
		infra:     newTestInfra(t, client),
	}
	scheduler.deleteProcessedTempFiles(ctx)

	failing = tenantDB.ReadOnlyConn.StoredFile.GetX(ctx, failing.ID)
	if failing.DeletedTemporaryFileAt != nil {
		t.Fatal("temporary object of failing file was marked as deleted")
	}
	for _, filex := range others {
		filex = tenantDB.ReadOnlyConn.StoredFile.GetX(ctx, filex.ID)
		if filex.DeletedTemporaryFileAt == nil {
			t.Fatalf("temporary object of %s was not deleted after a failed file", filex.Filename)
		}
	}
}

func storedFileIDs(files []*enttenant.StoredFile) []int64 {
	ids := make([]int64, 0, len(files))
	for _, filex := range files {
		ids = append(ids, filex.ID)
	}
	return ids
}

func TestClearAccountConversionClaimUsesTokenAndRestoresExpiry(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	mainDB := newTestMainDB(t)
	owner := createTestAccount(t, mainDB)
	tmpFile := createClaimedTemporaryFile(t, ctx, mainDB, owner.ID, "claim-token", time.Now())
	scheduler := &Scheduler{mainDB: mainDB}

	scheduler.clearAccountConversionClaim(ctx, tmpFile.ID, "replacement-token")
	tmpFile = mainDB.ReadOnlyConn.TemporaryFile.GetX(ctx, tmpFile.ID)
	if tmpFile.PersistenceClaimToken == nil || *tmpFile.PersistenceClaimToken != "claim-token" {
		t.Fatal("mismatched cleanup token changed the active claim")
	}
	if tmpFile.ExpiresAt != nil {
		t.Fatal("mismatched cleanup token changed expiry")
	}

	before := time.Now()
	scheduler.clearAccountConversionClaim(ctx, tmpFile.ID, "claim-token")
	tmpFile = mainDB.ReadOnlyConn.TemporaryFile.GetX(ctx, tmpFile.ID)
	if tmpFile.PersistenceClaimToken != nil || tmpFile.PersistenceTenantID != nil ||
		tmpFile.PersistenceLastProgressAt != nil {
		t.Fatalf("matching cleanup token did not clear claim fields: %#v", tmpFile)
	}
	if tmpFile.ExpiresAt == nil || tmpFile.ExpiresAt.Before(before.Add(temporaryAccountFileExpiry-time.Second)) ||
		tmpFile.ExpiresAt.After(time.Now().Add(temporaryAccountFileExpiry+time.Second)) {
		t.Fatalf("restored expiry is outside the expected bound: %v", tmpFile.ExpiresAt)
	}
}

func createTemporaryFileWithObject(
	t *testing.T,
	ctx context.Context,
	mainDB *sqlx.MainDB,
	ownerID int64,
	storagePath string,
	storageFilename string,
) *entmain.TemporaryFile {
	t.Helper()
	return mainDB.ReadWriteConn.TemporaryFile.Create().
		SetOwnerID(ownerID).
		SetFilename(storageFilename).
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath(storagePath).
		SetStorageFilename(storageFilename).
		SetUploadToken(storageFilename).
		SetUploadSucceededAt(time.Now()).
		SaveX(ctx)
}

func createStoredFileWithTempObject(
	t *testing.T,
	ctx context.Context,
	tenantDB *sqlx.TenantDB,
	temporaryStoragePath string,
	temporaryStorageFilename string,
) *enttenant.StoredFile {
	t.Helper()
	return tenantDB.ReadWriteConn.StoredFile.Create().
		SetFilename(temporaryStorageFilename).
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("tenant/final").
		SetStorageFilename(temporaryStorageFilename).
		SetTemporaryStoragePath(temporaryStoragePath).
		SetTemporaryStorageFilename(temporaryStorageFilename).
		SetUploadStartedAt(time.Now()).
		SaveX(ctx)
}

func assertLiveObject(t *testing.T, live map[string]struct{}, objectName string, want bool) {
	t.Helper()
	_, got := live[objectName]
	if got != want {
		t.Fatalf("live[%q] = %v, want %v", objectName, got, want)
	}
}

func assertStringSliceContains(t *testing.T, values []string, want string) {
	t.Helper()
	for _, value := range values {
		if value == want {
			return
		}
	}
	t.Fatalf("expected %q in %#v", want, values)
}

func createClaimedTemporaryFile(
	t *testing.T,
	ctx context.Context,
	mainDB *sqlx.MainDB,
	ownerID int64,
	claimToken string,
	lastProgressAt time.Time,
) *entmain.TemporaryFile {
	t.Helper()
	return mainDB.ReadWriteConn.TemporaryFile.Create().
		SetOwnerID(ownerID).
		SetFilename(claimToken + ".pdf").
		SetSize(10).
		SetSizeInStorage(10).
		SetStorageType(storagetype.S3).
		SetStoragePath("account/tmp").
		SetStorageFilename(claimToken + ".pdf").
		SetUploadToken(claimToken).
		SetUploadSucceededAt(lastProgressAt).
		SetPersistenceClaimToken(claimToken).
		SetPersistenceTenantID(42).
		SetPersistenceLastProgressAt(lastProgressAt).
		SaveX(ctx)
}

func TestReleaseStaleWebDAVAliasesDeletesOnlyInactiveAliases(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	tenantDBs := tenantdbs.NewTenantDBs(nil)
	tenantDBs.Store(1, tenantDB)
	space := tenantDB.ReadWriteConn.Space.Create().SetID(1).SetName("Test Space").SaveX(ctx)
	activeFile := tenantDB.ReadWriteConn.File.Create().
		SetSpaceID(space.ID).
		SetName("active.pdf").
		SetIsDirectory(false).
		SetIsInInbox(true).
		SetIndexedAt(time.Now()).
		SaveX(ctx)
	doneFile := tenantDB.ReadWriteConn.File.Create().
		SetSpaceID(space.ID).
		SetName("done.pdf").
		SetIsDirectory(false).
		SetIsInInbox(false).
		SetIndexedAt(time.Now()).
		SaveX(ctx)

	kept := tenantDB.ReadWriteConn.WebDAVResource.Create().
		SetSpaceID(space.ID).
		SetCredentialPublicID(entx.NewCIText("credential")).
		SetFileID(activeFile.ID).
		SetDavPath("/Inbox/active.pdf").
		SetState(webdavresourcemodel.Active).
		SaveX(ctx)
	removed := tenantDB.ReadWriteConn.WebDAVResource.Create().
		SetSpaceID(space.ID).
		SetCredentialPublicID(entx.NewCIText("credential")).
		SetFileID(doneFile.ID).
		SetDavPath("/Inbox/done.pdf").
		SetState(webdavresourcemodel.Active).
		SaveX(ctx)

	(&Scheduler{tenantDBs: tenantDBs}).releaseStaleWebDAVAliases(ctx)

	if _, err := tenantDB.ReadOnlyConn.WebDAVResource.Get(ctx, kept.ID); err != nil {
		t.Fatalf("expected active Inbox alias to remain: %v", err)
	}
	if _, err := tenantDB.ReadOnlyConn.WebDAVResource.Get(ctx, removed.ID); !enttenant.IsNotFound(err) {
		t.Fatalf("expected inactive alias to be deleted, got %v", err)
	}
}

func TestShouldScanOrphanTemporaryObjectsHourly(t *testing.T) {
	scheduler := &Scheduler{}
	now := time.Date(2026, 8, 24, 10, 0, 0, 0, time.UTC)

	if !scheduler.shouldScanOrphanTemporaryObjects(now) {
		t.Fatal("first orphan scan should run")
	}
	if scheduler.shouldScanOrphanTemporaryObjects(now.Add(59 * time.Minute)) {
		t.Fatal("orphan scan should be skipped before hourly cadence")
	}
	if !scheduler.shouldScanOrphanTemporaryObjects(now.Add(time.Hour)) {
		t.Fatal("orphan scan should run at hourly cadence")
	}
}

func newTestMainDB(t *testing.T) *sqlx.MainDB {
	t.Helper()

	client := entmaintest.Open(t, "sqlite3", "file:scheduler-main-test?mode=memory&cache=shared&_fk=1")
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Fatalf("close main db: %v", err)
		}
	})

	return &sqlx.MainDB{
		DB: &sqlx.DB[*entmain.Client, *entmain.Tx]{
			ReadOnlyConn:  client,
			ReadWriteConn: client,
		},
	}
}

func newTestTenantDB(t *testing.T) *sqlx.TenantDB {
	t.Helper()
	return newNamedTestTenantDB(t, "scheduler-tenant-test")
}

// newNamedTestTenantDB opens an in-memory tenant DB; DBs with the same name share their data.
func newNamedTestTenantDB(t *testing.T, name string) *sqlx.TenantDB {
	t.Helper()

	client := enttenanttest.Open(t, "sqlite3", "file:"+name+"?mode=memory&cache=shared&_fk=1")
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Fatalf("close tenant db: %v", err)
		}
	})

	return &sqlx.TenantDB{
		DB: &sqlx.DB[*enttenant.Client, *enttenant.Tx]{
			ReadOnlyConn:  client,
			ReadWriteConn: client,
		},
	}
}

func newTestS3Client(t *testing.T, handler http.HandlerFunc) *minio.Client {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client, err := minio.New(strings.TrimPrefix(server.URL, "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4("access-key", "secret-key", ""),
		Region: "us-east-1",
	})
	if err != nil {
		t.Fatalf("create S3 client: %v", err)
	}
	return client
}

func createTestAccount(t *testing.T, mainDB *sqlx.MainDB) *entmain.Account {
	t.Helper()
	return createTestAccountWithEmail(t, mainDB, "scheduler@example.com")
}

func createTestAccountWithEmail(t *testing.T, mainDB *sqlx.MainDB, email string) *entmain.Account {
	t.Helper()

	salt, ok := accountutil.RandomSalt()
	if !ok {
		t.Fatal("could not generate salt")
	}

	return mainDB.ReadWriteConn.Account.Create().
		SetEmail(entx.NewCIText(email)).
		SetFirstName("Scheduler").
		SetLastName("Test").
		SetLanguage(language.Unknown).
		SetRole(mainrole.User).
		SetPasswordSalt(salt).
		SetPasswordHash(accountutil.PasswordHash("secret", salt)).
		SaveX(context.Background())
}
