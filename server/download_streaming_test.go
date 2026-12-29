package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"

	"github.com/simpledms/simpledms/action/download"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	"github.com/simpledms/simpledms/db/enttenant/space"
	credentialmodel "github.com/simpledms/simpledms/model/main/webdavcredential"
	storedfilemodel "github.com/simpledms/simpledms/model/tenant/storedfile"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// A download lasts as long as the client needs to read it. Requests of all organizations share the
// read connections, so a few slow downloads must not use them up.
func TestSlowDownloadDoesNotKeepDatabaseConnections(t *testing.T) {
	t.Setenv("SIMPLEDMS_DB_READ_ONLY_MAX_OPEN_CONNS", "1")
	harness := newActionTestHarnessWithS3(t)
	urls, session, _ := newDownloadFixture(t, harness)

	for name, url := range urls {
		t.Run(name, func(t *testing.T) {
			otherStatus := 0
			client := &slowDownloadClient{ResponseRecorder: httptest.NewRecorder(), whileReading: func() {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				other := httptest.NewRecorder()
				harness.router.ServeHTTP(other, newDownloadRequest(ctx, url, session))
				otherStatus = other.Code
			}}
			harness.router.ServeHTTP(client, newDownloadRequest(t.Context(), url, session))

			if client.Code != http.StatusOK || !strings.Contains(client.Body.String(), "content") {
				t.Fatalf("download: status %d, body %q", client.Code, client.Body.String())
			}
			if otherStatus != http.StatusOK {
				t.Fatalf("request during the download: status %d, want 200", otherStatus)
			}
		})
	}
}

// Browsers save every response that ends normally, so an error must not end up in the file.
func TestDownloadOfMissingObjectIsNotSavedAsFile(t *testing.T) {
	s3Config := newTestS3Config(t)
	harness := newActionTestHarnessWithSaaSAndS3Config(t, true, s3Config)
	urls, session, tenantx := newDownloadFixture(t, harness)
	removeStoredObjects(t, harness, tenantx, s3Config)

	for name, url := range urls {
		t.Run(name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			harness.router.ServeHTTP(rr, newDownloadRequest(t.Context(), url, session))

			if rr.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500", rr.Code)
			}
			if got := rr.Header().Get("Content-Disposition"); got != "" {
				t.Fatalf("the error is offered as file: Content-Disposition %q", got)
			}
		})
	}
}

// The status is sent before the content is read. Compression removes the Content-Length, so
// clients notice a missing rest only if the connection is aborted.
func TestWebDAVReadOfMissingObjectIsNotReportedAsComplete(t *testing.T) {
	s3Config := newTestS3Config(t)
	harness, tenantx, spacex, username, secret := newWebDAVProtocolFixtureWithPermissions(
		t,
		newActionTestHarnessWithSaaSAndS3Config(t, true, s3Config),
		credentialmodel.Permissions{CanUploadToInbox: true, CanReadInbox: true},
	)
	fileURL := webDAVTestURL(tenantx, spacex, "/Inbox/scan.txt")
	upload := webDAVRequest(
		t, harness, username, secret, http.MethodPut, fileURL, strings.NewReader("content"), nil,
	)
	if upload.Code != http.StatusCreated {
		t.Fatalf("upload: status %d", upload.Code)
	}
	removeStoredObjects(t, harness, tenantx, s3Config)

	server := httptest.NewServer(newPublicHandler(harness.router))
	defer server.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+fileURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(username, secret)
	res, err := server.Client().Do(req)
	if err != nil {
		return
	}
	defer func() {
		_ = res.Body.Close()
	}()
	body, err := io.ReadAll(res.Body)
	if err == nil && res.StatusCode == http.StatusOK {
		t.Fatalf("the client got a complete file with content %q", body)
	}
}

func newDownloadFixture(
	t *testing.T,
	harness *actionTestHarness,
) (map[string]string, string, *entmain.Tenant) {
	t.Helper()
	accountx, tenantx := signUpAccount(t, harness, "download-streaming@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	tenantx = harness.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), tenantx.ID)

	var spaceID, fileID string
	err := withTenantContext(t, harness, accountx, tenantx, tenantDB, func(
		_ *entmain.Tx,
		_ *enttenant.Tx,
		tenantCtx *ctxx.TenantContext,
	) error {
		createSpaceViaCmd(t, harness.actions, tenantCtx, "Downloads")
		spacex := tenantCtx.TTx.Space.Query().Where(space.Name("Downloads")).OnlyX(tenantCtx)
		spaceCtx := ctxx.NewSpaceContext(tenantCtx, spacex)
		spaceID = spaceCtx.SpaceID
		filex := uploadSpaceFile(
			t, harness, spaceCtx, spaceCtx.SpaceRootDir().ID, "page.html", []byte("content"), false,
		)
		fileID = filex.PublicID.String()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	harness.router.RegisterPage(route.DownloadRoute(), download.NewDownload(harness.infra).Handler)
	harness.router.RegisterPage(
		route.OriginalSourceRoute(),
		download.NewPreview(harness.infra).OriginalSourceHandler,
	)
	tenantID := tenantx.PublicID.String()
	return map[string]string{
		"download":            route.Download(tenantID, spaceID, fileID),
		"HTML source preview": route.OriginalSource(tenantID, spaceID, fileID),
	}, createSessionForAccountForRulesTest(t, harness, accountx.ID), tenantx
}

func newDownloadRequest(ctx context.Context, url, session string) *http.Request {
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
	return req
}

func removeStoredObjects(
	t *testing.T,
	harness *actionTestHarness,
	tenantx *entmain.Tenant,
	s3Config *testS3Config,
) {
	t.Helper()
	ctx := tenantprivacy.DecisionContext(t.Context(), tenantprivacy.Allow)
	for _, stored := range mustTenantDB(t, harness, tenantx.ID).ReadOnlyConn.StoredFile.Query().AllX(ctx) {
		objectName, err := storedfilemodel.NewStoredFile(stored).ObjectNameWithPrefix()
		if err != nil {
			t.Fatal(err)
		}
		err = s3Config.client.RemoveObject(
			ctx, s3Config.bucketName, objectName, minio.RemoveObjectOptions{},
		)
		if err != nil {
			t.Fatal(err)
		}
	}
}
