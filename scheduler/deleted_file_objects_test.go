package scheduler

import (
	"context"
	"fmt"
	"path"
	"slices"
	"testing"
	"time"

	"entgo.io/ent/privacy"

	"github.com/simpledms/simpledms/model/main/common/storagetype"
	"github.com/simpledms/simpledms/pathx"
)

func TestFailedObjectRemovalsDoNotBlockLaterFiles(t *testing.T) {
	ctx := privacy.DecisionContext(t.Context(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	store, client := newTestObjectStore(t)
	scheduler := NewScheduler(newTestInfra(t, client), nil, newTestTenantDBs(tenantDB), client, "bucket", nil, nil, nil)

	const later = "tenants/test/files/later"
	queue := tenantDB.ReadWriteConn.ObjectRemoval
	for i := range 100 {
		queue.Create().SetObjectName(fmt.Sprintf("tenants/test/files/blocked-%d", i)).ExecX(ctx)
	}
	store.put(later, time.Now())
	queue.Create().SetObjectName(later).ExecX(ctx)
	store.failDelete = func(key string) bool { return key != later }

	scheduler.removeObjectsOfDeletedFiles(ctx)
	scheduler.removeObjectsOfDeletedFiles(ctx)
	if !slices.Contains(store.deleted(), later) || queue.Query().CountX(ctx) != 100 {
		t.Fatal("a full batch of failed removals blocked a later object")
	}
	store.failDelete = nil
	scheduler.removeObjectsOfDeletedFiles(ctx)
	if count := queue.Query().CountX(ctx); count != 0 {
		t.Fatalf("%d objects were not retried after storage recovered", count)
	}
}

// The objects of permanently deleted files are removed after the deletion was committed. A failed
// request to the storage is repeated, and an object that another stored file uses is kept.
func TestObjectsOfPermanentlyDeletedFilesAreRemovedFromStorage(t *testing.T) {
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	tenantDB := newTestTenantDB(t)
	store, client := newTestObjectStore(t)
	infra := newTestInfra(t, client)
	scheduler := NewScheduler(infra, nil, newTestTenantDBs(tenantDB), client, "bucket", nil, nil, nil)

	tenantDB.ReadWriteConn.Space.Create().SetID(1).SetName("Space").SaveX(ctx)
	const tenantID = "tenant-public"
	finalPath := pathx.S3StoragePrefix(tenantID)
	temporaryPath := pathx.S3TemporaryStoragePrefix(tenantID)
	createFile := func(name, storageFilename string) int64 {
		t.Helper()
		for _, prefix := range []string{finalPath, temporaryPath} {
			store.put(path.Join(prefix, storageFilename), time.Now())
		}
		storedFilex := tenantDB.ReadWriteConn.StoredFile.Create().
			SetFilename(name).
			SetSize(1).
			SetSizeInStorage(1).
			SetStorageType(storagetype.S3).
			SetStoragePath(finalPath).
			SetStorageFilename(storageFilename).
			SetTemporaryStoragePath(temporaryPath).
			SetTemporaryStorageFilename(storageFilename).
			SetUploadSucceededAt(time.Now()).
			SaveX(ctx)
		filex := tenantDB.ReadWriteConn.File.Create().
			SetName(name).
			SetIsDirectory(false).
			SetIndexedAt(time.Now()).
			SetDeletedAt(time.Now()).
			SetSpaceID(1).
			SaveX(ctx)
		tenantDB.ReadWriteConn.FileVersion.Create().
			SetFileID(filex.ID).
			SetStoredFileID(storedFilex.ID).
			SetVersionNumber(1).
			SaveX(ctx)
		return filex.ID
	}
	deletedFileID := createFile("deleted.pdf", "deleted.gz.age")
	aliasFileID := createFile("alias.pdf", "shared.gz.age")
	createFile("kept.pdf", "shared.gz.age")

	tx, err := tenantDB.Tx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	err = infra.FileSystem().PermanentFileDeletion().UnsafeDeleteFiles(
		context.Background(), tx, tenantID, []int64{deletedFileID, aliasFileID},
	)
	if err != nil {
		t.Fatal(err)
	}
	if deleted := store.deleted(); len(deleted) > 0 {
		t.Fatalf("objects %v were removed before the deletion was committed", deleted)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	finalObject := path.Join(finalPath, "deleted.gz.age")
	temporaryObject := path.Join(temporaryPath, "deleted.gz.age")
	store.failDelete = func(key string) bool { return key == finalObject }
	scheduler.removeObjectsOfDeletedFiles(ctx)
	store.failDelete = nil
	scheduler.removeObjectsOfDeletedFiles(ctx)

	want := []string{finalObject, finalObject, temporaryObject}
	slices.Sort(want)
	if deleted := store.deleted(); !slices.Equal(deleted, want) {
		t.Errorf("removed objects = %v, want %v", deleted, want)
	}
	if count := tenantDB.ReadOnlyConn.ObjectRemoval.Query().CountX(ctx); count != 0 {
		t.Errorf("%d objects are still queued", count)
	}
}
