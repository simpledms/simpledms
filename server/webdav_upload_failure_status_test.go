package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	enttenantfile "github.com/simpledms/simpledms/db/enttenant/file"
	enttenantwebdavresource "github.com/simpledms/simpledms/db/enttenant/webdavresource"
)

// Server-side failures without a specific mapping are reported as 500 with generic text, not as
// the library's 405, which would tell a client that PUT or MOVE is not allowed at all.

func TestWebDAVStorageFailureDuringUploadIsInternalServerError(t *testing.T) {
	// The stub rejects every request; a non-retryable status keeps the S3 client from backing off.
	harness := newActionTestHarnessWithSaaSAndS3Config(t, true, &testS3Config{
		client:     newStubS3Client(t, http.StatusForbidden),
		bucketName: "stub-bucket",
	})
	_, tenantx, spacex, username, secret := newWebDAVProtocolFixtureWithHarness(t, harness)

	rr := webDAVRequest(t, harness, username, secret, "PUT",
		webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf"), strings.NewReader("scan"), nil)
	assertWebDAVInternalServerError(t, rr)
}

func TestWebDAVPanicBeforeFinalizationIsInternalServerError(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	original := harness.mainDB.ReadWriteConn
	t.Cleanup(func() { harness.mainDB.ReadWriteConn = original })
	driver := &webDAVCommitHookDriver{
		Driver: original.Driver(),
		// The first main transaction after the body is the finalization's main write lock.
		beforeTx: func() { panic("injected panic before finalization") },
	}
	harness.mainDB.ReadWriteConn = entmain.NewClient(entmain.Driver(driver))

	rr := putWebDAVFinalizationTestFile(t, harness, driver, username, secret,
		webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf"))
	if driver.armed.Load() {
		t.Fatal("panic before finalization was not injected")
	}
	assertWebDAVInternalServerError(t, rr)
}

func TestWebDAVFinalizationCommitFailureIsInternalServerError(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	tenantDB := mustTenantDB(t, harness, tenantx.ID)
	original := tenantDB.ReadWriteConn
	t.Cleanup(func() { tenantDB.ReadWriteConn = original })
	driver := &webDAVCommitHookDriver{
		Driver:    original.Driver(),
		statement: "INSERT INTO `" + enttenantfile.Table + "`",
		beforeCommit: func() error {
			return errors.New("injected finalization commit failure")
		},
	}
	tenantDB.ReadWriteConn = enttenant.NewClient(enttenant.Driver(driver))

	rr := putWebDAVFinalizationTestFile(t, harness, driver, username, secret,
		webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf"))
	if driver.armed.Load() {
		t.Fatal("finalization commit failure was not injected")
	}
	assertWebDAVInternalServerError(t, rr)
}

func TestWebDAVReservationCommitFailureIsInternalServerError(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	tenantDB := mustTenantDB(t, harness, tenantx.ID)
	original := tenantDB.ReadWriteConn
	t.Cleanup(func() { tenantDB.ReadWriteConn = original })
	driver := &webDAVCommitHookDriver{
		Driver:    original.Driver(),
		statement: "INSERT INTO `" + enttenantwebdavresource.Table + "`",
		beforeCommit: func() error {
			return errors.New("injected reservation commit failure")
		},
	}
	driver.armed.Store(true)
	tenantDB.ReadWriteConn = enttenant.NewClient(enttenant.Driver(driver))

	rr := webDAVRequest(t, harness, username, secret, "PUT",
		webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf"), strings.NewReader("scan"), nil)
	if driver.armed.Load() {
		t.Fatal("reservation commit failure was not injected")
	}
	assertWebDAVInternalServerError(t, rr)
}

func TestWebDAVMoveCommitFailureIsInternalServerError(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	if rr := webDAVRequest(t, harness, username, secret, "PUT",
		webDAVTestURL(tenantx, spacex, "/Inbox/a.pdf"), strings.NewReader("a"), nil,
	); rr.Code != http.StatusCreated {
		t.Fatalf("put a: %d %s", rr.Code, rr.Body.String())
	}
	tenantDB := mustTenantDB(t, harness, tenantx.ID)
	original := tenantDB.ReadWriteConn
	t.Cleanup(func() { tenantDB.ReadWriteConn = original })
	driver := &webDAVCommitHookDriver{
		Driver:    original.Driver(),
		statement: "UPDATE `" + enttenantfile.Table + "`",
		beforeCommit: func() error {
			return errors.New("injected rename commit failure")
		},
	}
	driver.armed.Store(true)
	tenantDB.ReadWriteConn = enttenant.NewClient(enttenant.Driver(driver))

	rr := webDAVRequest(t, harness, username, secret, "MOVE",
		webDAVTestURL(tenantx, spacex, "/Inbox/a.pdf"), nil, func(req *http.Request) {
			req.Header.Set("Destination", webDAVTestURL(tenantx, spacex, "/Inbox/b.pdf"))
		})
	if driver.armed.Load() {
		t.Fatal("rename commit failure was not injected")
	}
	assertWebDAVInternalServerError(t, rr)
}

func assertWebDAVInternalServerError(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	if rr.Code != http.StatusInternalServerError {
		t.Errorf("expected 500, got %d: %s", rr.Code, rr.Body.String())
	}
	if body := rr.Body.String(); body != http.StatusText(rr.Code) {
		t.Errorf("expected generic status text body, got %q", body)
	}
}
