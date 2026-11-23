package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/db/entmain"
	mainprivacy "github.com/simpledms/simpledms/db/entmain/privacy"
	entmainwebdavcredential "github.com/simpledms/simpledms/db/entmain/webdavcredential"
	"github.com/simpledms/simpledms/db/enttenant"
	enttenantfile "github.com/simpledms/simpledms/db/enttenant/file"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	"github.com/simpledms/simpledms/db/sqlx"
)

const webDAVFinalizationContent = "scanned page"

// The main write transaction is the lock that serializes revocation against finalization, so
// it must still be held while the tenant finalization commits.
func TestWebDAVRevocationDuringFinalizationCommitSerializesAfterUpload(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	tenantDB := mustTenantDB(t, harness, tenantx.ID)
	original := tenantDB.ReadWriteConn
	var revokeErr error
	revokeAttempted := false
	driver := &webDAVCommitHookDriver{
		Driver:    original.Driver(),
		statement: "INSERT INTO `" + enttenantfile.Table + "`",
	}
	driver.beforeCommit = func() error {
		revokeAttempted = true
		revokeCtx, cancel := context.WithTimeout(
			mainprivacy.DecisionContext(context.Background(), mainprivacy.Allow),
			200*time.Millisecond,
		)
		defer cancel()
		revokeErr = revokeWebDAVCredentialByUsername(revokeCtx, harness, username)
		return nil
	}
	tenantDB.ReadWriteConn = enttenant.NewClient(enttenant.Driver(driver))
	t.Cleanup(func() { tenantDB.ReadWriteConn = original })

	rr := putWebDAVFinalizationTestFile(t, harness, driver, username, secret,
		webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf"))
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected PUT created, got %d: %s", rr.Code, rr.Body.String())
	}
	if !revokeAttempted {
		t.Fatal("tenant finalization commit hook did not run")
	}
	if revokeErr == nil {
		t.Fatal("revocation committed between the authorization check and the tenant " +
			"finalization commit")
	}
	if !errors.Is(revokeErr, context.DeadlineExceeded) {
		t.Fatalf("expected revocation to wait for the main write lock, got %v", revokeErr)
	}
	assertWebDAVFinalizedFile(t, tenantDB, "scan.pdf")
}

// Once the tenant finalization has committed, the upload is final; the main transaction only
// carries the credential's last-used touch.
func TestWebDAVMainCommitFailureAfterTenantFinalizationKeepsUpload(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	tenantDB := mustTenantDB(t, harness, tenantx.ID)
	original := harness.mainDB.ReadWriteConn
	driver := &webDAVCommitHookDriver{
		Driver:    original.Driver(),
		statement: "UPDATE `" + entmainwebdavcredential.Table + "`",
		beforeCommit: func() error {
			return errors.New("injected main commit failure")
		},
	}
	harness.mainDB.ReadWriteConn = entmain.NewClient(entmain.Driver(driver))
	t.Cleanup(func() { harness.mainDB.ReadWriteConn = original })

	rr := putWebDAVFinalizationTestFile(t, harness, driver, username, secret,
		webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf"))
	if driver.armed.Load() {
		t.Fatal("main finalization commit hook did not run")
	}
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected PUT created despite main commit failure, got %d: %s",
			rr.Code, rr.Body.String())
	}
	assertWebDAVFinalizedFile(t, tenantDB, "scan.pdf")
}

func putWebDAVFinalizationTestFile(
	t *testing.T,
	harness *actionTestHarness,
	driver *webDAVCommitHookDriver,
	username string,
	secret string,
	url string,
) *httptest.ResponseRecorder {
	t.Helper()
	body := &webDAVArmingBody{r: strings.NewReader(webDAVFinalizationContent), driver: driver}
	return webDAVRequest(t, harness, username, secret, "PUT", url, body, func(req *http.Request) {
		req.ContentLength = int64(len(webDAVFinalizationContent))
	})
}

func revokeWebDAVCredentialByUsername(
	ctx context.Context,
	harness *actionTestHarness,
	username string,
) error {
	return harness.mainDB.ReadWriteConn.WebDAVCredential.Update().
		Where(entmainwebdavcredential.Username(username)).
		SetRevokedAt(time.Now()).
		Exec(ctx)
}

func assertWebDAVFinalizedFile(t *testing.T, tenantDB *sqlx.TenantDB, filename string) {
	t.Helper()
	count := tenantDB.ReadOnlyConn.File.Query().
		Where(enttenantfile.Name(filename), enttenantfile.IsInInbox(true)).
		CountX(tenantprivacy.DecisionContext(context.Background(), tenantprivacy.Allow))
	if count != 1 {
		t.Fatalf("expected one finalized Inbox file %q, got %d", filename, count)
	}
}
