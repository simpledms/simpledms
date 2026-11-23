package server

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	mainprivacy "github.com/simpledms/simpledms/db/entmain/privacy"
	"github.com/simpledms/simpledms/db/enttenant"
	enttenantfile "github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/pathx"
)

// A tenant in maintenance mode may have a half-migrated database. WebDAV refuses with a
// retryable 503 before touching it, and works again once maintenance ends.
func TestWebDAVTenantInMaintenanceModeIsUnavailable(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	if rr := webDAVRequest(t, harness, username, secret, "PUT",
		webDAVTestURL(tenantx, spacex, "/Inbox/a.pdf"), strings.NewReader("a"), nil,
	); rr.Code != http.StatusCreated {
		t.Fatalf("put before maintenance: %d %s", rr.Code, rr.Body.String())
	}
	tenantDB := mustTenantDB(t, harness, tenantx.ID)
	allowCtx := mainprivacy.DecisionContext(context.Background(), mainprivacy.Allow)
	harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(tenantx.ID).
		SetMaintenanceModeEnabledAt(time.Now()).
		ExecX(allowCtx)
	before := snapshotWebDAVTenantState(t, harness, tenantx.PublicID.String(), tenantDB)

	// Any transaction or query outside a transaction on the tenant DB disarms a driver.
	readDriver := &webDAVCommitHookDriver{
		Driver:      tenantDB.ReadOnlyConn.Driver(),
		beforeTx:    func() {},
		beforeQuery: func() error { return nil },
	}
	writeDriver := &webDAVCommitHookDriver{
		Driver:      tenantDB.ReadWriteConn.Driver(),
		beforeTx:    func() {},
		beforeQuery: func() error { return nil },
	}
	readDriver.armed.Store(true)
	writeDriver.armed.Store(true)
	originalRead, originalWrite := tenantDB.ReadOnlyConn, tenantDB.ReadWriteConn
	tenantDB.ReadOnlyConn = enttenant.NewClient(enttenant.Driver(readDriver))
	tenantDB.ReadWriteConn = enttenant.NewClient(enttenant.Driver(writeDriver))
	restoreConns := func() {
		tenantDB.ReadOnlyConn, tenantDB.ReadWriteConn = originalRead, originalWrite
	}
	t.Cleanup(restoreConns)

	requests := webDAVMaintenanceRequests(tenantx.PublicID.String(), spacex.PublicID.String())
	for _, tc := range requests {
		rr := webDAVRequest(t, harness, username, secret, tc.method, tc.url, tc.body(), tc.mutate)
		if rr.Code != http.StatusServiceUnavailable ||
			rr.Body.String() != http.StatusText(http.StatusServiceUnavailable) {
			t.Errorf("%s %s in maintenance: got %d %q", tc.method, tc.url, rr.Code, rr.Body.String())
		}
	}
	wrongSecret := webDAVRequest(t, harness, username, "wrong-secret", "PROPFIND",
		webDAVTestURL(tenantx, spacex, "/Inbox/"), strings.NewReader(webDAVPropfindBody), nil)
	if wrongSecret.Code != http.StatusUnauthorized ||
		wrongSecret.Header().Get("WWW-Authenticate") != webDAVRealmExpected {
		t.Errorf("wrong secret in maintenance: got %d", wrongSecret.Code)
	}
	if !readDriver.armed.Load() || !writeDriver.armed.Load() {
		t.Error("requests for a tenant in maintenance used its database")
	}
	restoreConns()
	if after := snapshotWebDAVTenantState(
		t, harness, tenantx.PublicID.String(), tenantDB,
	); after != before {
		t.Errorf("requests in maintenance changed tenant state: %+v -> %+v", before, after)
	}

	harness.mainDB.ReadWriteConn.Tenant.UpdateOneID(tenantx.ID).
		ClearMaintenanceModeEnabledAt().
		ExecX(allowCtx)
	for _, tc := range requests {
		rr := webDAVRequest(t, harness, username, secret, tc.method, tc.url, tc.body(), tc.mutate)
		if rr.Code != tc.wantAfter {
			t.Errorf("%s %s after maintenance: expected %d, got %d %s",
				tc.method, tc.url, tc.wantAfter, rr.Code, rr.Body.String())
		}
	}
}

type webDAVMaintenanceRequest struct {
	method    string
	url       string
	content   string
	mutate    func(*http.Request)
	wantAfter int
}

func (qq webDAVMaintenanceRequest) body() io.Reader {
	if qq.content == "" {
		return nil
	}
	return strings.NewReader(qq.content)
}

func webDAVMaintenanceRequests(tenantID string, spaceID string) []webDAVMaintenanceRequest {
	url := func(suffix string) string {
		return "/webdav/" + tenantID + "/" + spaceID + suffix
	}
	depth := func(req *http.Request) { req.Header.Set("Depth", "1") }
	return []webDAVMaintenanceRequest{
		{method: http.MethodOptions, url: url("/"), wantAfter: http.StatusOK},
		{method: http.MethodGet, url: url("/Inbox"), wantAfter: http.StatusOK},
		{
			method:    "PROPFIND",
			url:       url("/Inbox/"),
			content:   webDAVPropfindBody,
			mutate:    depth,
			wantAfter: http.StatusMultiStatus,
		},
		{method: "PUT", url: url("/Inbox/e.pdf"), wantAfter: http.StatusCreated},
		{method: "PUT", url: url("/Inbox/b.pdf"), content: "b", wantAfter: http.StatusCreated},
		{
			method: "MOVE",
			url:    url("/Inbox/a.pdf"),
			mutate: func(req *http.Request) {
				req.Header.Set("Destination", url("/Inbox/c.pdf"))
			},
			wantAfter: http.StatusCreated,
		},
		{
			method:  "LOCK",
			url:     url("/Inbox/d.pdf"),
			content: webDAVLockBody,
			mutate: func(req *http.Request) {
				req.Header.Set("Depth", "0")
			},
			wantAfter: http.StatusCreated,
		},
	}
}

type webDAVTenantState struct {
	files          int
	storedFiles    int
	resources      int
	storageObjects int
}

func snapshotWebDAVTenantState(
	t *testing.T,
	harness *actionTestHarness,
	tenantPublicID string,
	tenantDB *sqlx.TenantDB,
) webDAVTenantState {
	t.Helper()
	ctx := webDAVRaceInspectionContext()
	conn := tenantDB.ReadOnlyConn
	state := webDAVTenantState{
		files:       conn.File.Query().Where(enttenantfile.IsDirectory(false)).CountX(ctx),
		storedFiles: conn.StoredFile.Query().CountX(ctx),
		resources:   conn.WebDAVResource.Query().CountX(ctx),
	}
	for _, prefix := range []string{
		pathx.S3TemporaryStoragePrefix(tenantPublicID),
		pathx.S3StoragePrefix(tenantPublicID),
	} {
		objects, err := harness.infra.FileSystem().UnsafeObjectSizes(ctx, prefix)
		if err != nil {
			t.Fatal(err)
		}
		state.storageObjects += len(objects)
	}
	return state
}
