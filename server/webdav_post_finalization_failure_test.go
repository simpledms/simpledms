package server

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/db/enttenant"
	enttenantfile "github.com/simpledms/simpledms/db/enttenant/file"
	enttenantstoredfile "github.com/simpledms/simpledms/db/enttenant/storedfile"
	"github.com/simpledms/simpledms/db/sqlx"
)

// After the finalization commit the temporary object is the only copy of the file until the
// scheduler copies it, so a failing MIME refinement must neither fail the upload nor remove it.
func TestWebDAVFailureAfterFinalizationKeepsUploadReadable(t *testing.T) {
	for name, fail := range map[string]func() error{
		"error": func() error { return errors.New("injected MIME refinement failure") },
		"panic": func() error { panic("injected MIME refinement panic") },
	} {
		t.Run(name, func(t *testing.T) {
			harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
			tenantDB := mustTenantDB(t, harness, tenantx.ID)
			originalRead := tenantDB.ReadOnlyConn
			originalWrite := tenantDB.ReadWriteConn
			t.Cleanup(func() {
				tenantDB.ReadOnlyConn = originalRead
				tenantDB.ReadWriteConn = originalWrite
			})
			// The MIME refinement starts by reading the stored file outside a transaction.
			readDriver := &webDAVCommitHookDriver{
				Driver:      originalRead.Driver(),
				statement:   "FROM `" + enttenantstoredfile.Table + "`",
				beforeQuery: fail,
			}
			writeDriver := &webDAVCommitHookDriver{
				Driver:    originalWrite.Driver(),
				statement: "INSERT INTO `" + enttenantfile.Table + "`",
				beforeCommit: func() error {
					readDriver.armed.Store(true)
					return nil
				},
			}
			tenantDB.ReadOnlyConn = enttenant.NewClient(enttenant.Driver(readDriver))
			tenantDB.ReadWriteConn = enttenant.NewClient(enttenant.Driver(writeDriver))

			rr := putWebDAVFinalizationTestFile(t, harness, writeDriver, username, secret,
				webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf"))
			if writeDriver.armed.Load() || readDriver.armed.Load() {
				t.Fatal("post-finalization failure was not injected")
			}
			tenantDB.ReadOnlyConn = originalRead
			if rr.Code != http.StatusCreated {
				t.Errorf("expected PUT created, got %d: %s", rr.Code, rr.Body.String())
			}
			assertWebDAVFinalizedFile(t, tenantDB, "scan.pdf")

			assertWebDAVTemporaryObjectKept(t, harness, tenantDB)
		})
	}
}

// A commit error after a successful commit is ambiguous to the caller; the committed upload must
// stay readable.
func TestWebDAVAmbiguousFinalizationCommitKeepsUploadReadable(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	tenantDB := mustTenantDB(t, harness, tenantx.ID)
	original := tenantDB.ReadWriteConn
	t.Cleanup(func() { tenantDB.ReadWriteConn = original })
	driver := &webDAVCommitHookDriver{
		Driver:    original.Driver(),
		statement: "INSERT INTO `" + enttenantfile.Table + "`",
		afterCommit: func() error {
			return errors.New("injected error after finalization commit")
		},
	}
	tenantDB.ReadWriteConn = enttenant.NewClient(enttenant.Driver(driver))

	rr := putWebDAVFinalizationTestFile(t, harness, driver, username, secret,
		webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf"))
	if driver.armed.Load() {
		t.Fatal("ambiguous finalization commit was not injected")
	}
	// The handler cannot know that the commit persisted, so it reports a server failure.
	assertWebDAVInternalServerError(t, rr)
	assertWebDAVFinalizedFile(t, tenantDB, "scan.pdf")
	assertWebDAVTemporaryObjectKept(t, harness, tenantDB)
}

func assertWebDAVTemporaryObjectKept(
	t *testing.T,
	harness *actionTestHarness,
	tenantDB *sqlx.TenantDB,
) {
	t.Helper()
	ctx := webDAVRaceInspectionContext()
	storedFile := tenantDB.ReadOnlyConn.StoredFile.Query().OnlyX(ctx)
	if storedFile.UploadSucceededAt == nil {
		t.Fatal("stored file is not finalized")
	}
	sizes, err := harness.infra.FileSystem().UnsafeObjectSizes(
		ctx,
		storedFile.TemporaryStoragePath,
	)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for objectName, size := range sizes {
		if strings.HasSuffix(objectName, "/"+storedFile.TemporaryStorageFilename) &&
			size == storedFile.SizeInStorage {
			found = true
		}
	}
	if !found {
		t.Fatalf("temporary object %s of the finalized file was removed",
			storedFile.TemporaryStorageFilename)
	}
}
