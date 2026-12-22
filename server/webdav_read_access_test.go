package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	mainprivacy "github.com/simpledms/simpledms/db/entmain/privacy"
	"github.com/simpledms/simpledms/db/enttenant"
	enttenantfile "github.com/simpledms/simpledms/db/enttenant/file"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/model/main/common/language"
	credentialmodel "github.com/simpledms/simpledms/model/main/webdavcredential"
	"github.com/simpledms/simpledms/model/tenant/filing"
)

// A credential that may read the Inbox lists and downloads its files. Later files with a
// duplicate Inbox name are listed with their public ID, and listed files cannot be overwritten.
func TestWebDAVReadInboxCredentialListsAndDownloadsInboxFiles(t *testing.T) {
	endpoint := envOrDefault("SIMPLEDMS_S3_ENDPOINT", "localhost:7070")
	requireWebDAVS3(t, endpoint)
	harness, tenantx, spacex, username, secret := newWebDAVProtocolFixtureWithPermissions(
		t,
		newActionTestHarnessWithSaaSAndS3(t, true),
		credentialmodel.Permissions{CanUploadToInbox: true, CanReadInbox: true},
	)
	request := func(method, suffix string, body io.Reader, mutate func(*http.Request)) string {
		t.Helper()
		rr := webDAVRequest(t, harness, username, secret, method, webDAVTestURL(tenantx, spacex, suffix), body, mutate)
		return rr.Result().Status + "\n" + rr.Body.String()
	}
	// A fixed order, because the oldest of the files with the same name is listed without its ID.
	for _, upload := range [][2]string{{"/Inbox/a.pdf", "alpha"}, {"/Inbox/b.pdf", "beta"}} {
		if got := request("PUT", upload[0], strings.NewReader(upload[1]), nil); !strings.HasPrefix(got, "201") {
			t.Fatalf("PUT %s: %s", upload[0], got)
		}
	}
	tenantCtx := tenantprivacy.DecisionContext(context.Background(), tenantprivacy.Allow)
	mustTenantDB(t, harness, tenantx.ID).ReadWriteConn.File.Update().
		Where(enttenantfile.Name("b.pdf")).
		SetName("a.pdf").
		ExecX(tenantCtx)
	betaID := mustTenantDB(t, harness, tenantx.ID).ReadOnlyConn.File.Query().
		Where(enttenantfile.Name("a.pdf")).
		Order(enttenantfile.ByID()).
		AllX(tenantCtx)[1].PublicID.String()
	if got := request("PUT", "/Inbox/c.pdf", strings.NewReader("gamma"), nil); !strings.HasPrefix(got, "201") {
		t.Fatalf("PUT c.pdf: %s", got)
	}
	// The destination lists the beta file, but a MOVE never sees it. Gamma takes the listed
	// name as its DMS name, so beta falls back to a numbered name and no file is hidden.
	moved := request("MOVE", "/Inbox/c.pdf", nil, func(req *http.Request) {
		req.Header.Set("Destination", webDAVTestURL(tenantx, spacex, "/Inbox/a."+betaID+".pdf"))
		req.Header.Set("Overwrite", "T")
	})
	if !strings.HasPrefix(moved, "201") {
		t.Fatalf("MOVE onto listed name: %s", moved)
	}

	listing := request("PROPFIND", "/Inbox/", strings.NewReader(webDAVPropfindBody), func(req *http.Request) {
		req.Header.Set("Depth", "1")
	})
	for _, name := range []string{"a.pdf", "a." + betaID + ".pdf", "a." + betaID + " (2).pdf"} {
		if !strings.Contains(listing, "<D:displayname>"+name+"</D:displayname>") {
			t.Fatalf("Inbox listing misses %q: %s", name, listing)
		}
	}
	if !strings.HasPrefix(listing, "207") || strings.Count(listing, "<D:response>") != 4 {
		t.Fatalf("expected Inbox and three files: %s", listing)
	}

	for path, want := range map[string]string{
		"/Inbox/a.pdf":                      "alpha",
		"/Inbox/a." + betaID + "%20(2).pdf": "beta",
		"/Inbox/a." + betaID + ".pdf":       "gamma",
	} {
		rr := webDAVRequest(t, harness, username, secret, http.MethodGet, webDAVTestURL(tenantx, spacex, path), nil, nil)
		if rr.Code != http.StatusOK || rr.Body.String() != want || rr.Header().Get("ETag") == "" {
			t.Fatalf("GET %s: %d %q etag %q", path, rr.Code, rr.Body.String(), rr.Header().Get("ETag"))
		}
		// Uploaded bytes are sandboxed like browser downloads, see the uploaded file ADR.
		if rr.Header().Get("Content-Security-Policy") != "sandbox" ||
			rr.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("GET %s lacks download security headers: %#v", path, rr.Header())
		}
	}
	ranged := webDAVRequest(t, harness, username, secret, http.MethodGet, webDAVTestURL(tenantx, spacex, "/Inbox/a.pdf"), nil, func(req *http.Request) {
		req.Header.Set("Range", "bytes=1-3")
	})
	if ranged.Code != http.StatusPartialContent || ranged.Body.String() != "lph" {
		t.Fatalf("ranged GET: %d %q", ranged.Code, ranged.Body.String())
	}
	head := webDAVRequest(t, harness, username, secret, http.MethodHead, webDAVTestURL(tenantx, spacex, "/Inbox/a.pdf"), nil, nil)
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "5" {
		t.Fatalf("HEAD: %d %q length %q", head.Code, head.Body.String(), head.Header().Get("Content-Length"))
	}

	root := request("PROPFIND", "/", strings.NewReader(webDAVPropfindBody), func(req *http.Request) {
		req.Header.Set("Depth", "1")
	})
	if !strings.Contains(root, "/Inbox/") || strings.Contains(root, "Files") {
		t.Fatalf("root must list Inbox but no Files folder: %s", root)
	}
}

// Files mirrors the Space's folder tree read-only, under the account language's folder name.
func TestWebDAVReadFilesCredentialMirrorsFolderTreeInAccountLanguage(t *testing.T) {
	endpoint := envOrDefault("SIMPLEDMS_S3_ENDPOINT", "localhost:7070")
	requireWebDAVS3(t, endpoint)
	harness, tenantx, spacex, username, secret := newWebDAVProtocolFixtureWithPermissions(
		t,
		newActionTestHarnessWithSaaSAndS3(t, true),
		credentialmodel.Permissions{CanUploadToInbox: true, CanReadFiles: true},
	)
	harness.mainDB.ReadWriteConn.Account.Update().
		SetLanguage(language.German).
		ExecX(mainprivacy.DecisionContext(context.Background(), mainprivacy.Allow))
	request := func(method, suffix string, body io.Reader, mutate func(*http.Request)) string {
		t.Helper()
		rr := webDAVRequest(t, harness, username, secret, method, webDAVTestURL(tenantx, spacex, suffix), body, mutate)
		return rr.Result().Status + "\n" + rr.Body.String()
	}
	for path, content := range map[string]string{"/Inbox/offer.pdf": "offer", "/Inbox/scan.pdf": "scan"} {
		if got := request("PUT", path, strings.NewReader(content), nil); !strings.HasPrefix(got, "201") {
			t.Fatalf("PUT %s: %s", path, got)
		}
	}
	tenantCtx := tenantprivacy.DecisionContext(context.Background(), tenantprivacy.Allow)
	tenantDB := mustTenantDB(t, harness, tenantx.ID).ReadWriteConn
	rootDir := tenantDB.File.Query().
		Where(enttenantfile.SpaceID(spacex.ID), enttenantfile.IsRootDir(true)).
		OnlyX(tenantCtx)
	contracts := tenantDB.File.Create().
		SetSpaceID(spacex.ID).
		SetName("Contracts").
		SetIsDirectory(true).
		SetParentID(rootDir.ID).
		SetIndexedAt(time.Now()).
		SaveX(tenantCtx)
	tenantDB.File.Update().
		Where(enttenantfile.Name("offer.pdf")).
		SetIsInInbox(false).
		SetParentID(contracts.ID).
		ExecX(tenantCtx)

	depthOne := func(req *http.Request) { req.Header.Set("Depth", "1") }
	root := request("PROPFIND", "/", strings.NewReader(webDAVPropfindBody), depthOne)
	if !strings.Contains(root, "/Inbox/") || !strings.Contains(root, "/Dateien/") {
		t.Fatalf("root must list Inbox and the German Files folder: %s", root)
	}
	files := request("PROPFIND", "/Dateien/", strings.NewReader(webDAVPropfindBody), depthOne)
	if !strings.Contains(files, "/Dateien/Contracts/") || strings.Contains(files, "scan.pdf") {
		t.Fatalf("Files folder must list folders but no Inbox files: %s", files)
	}
	folder := request("PROPFIND", "/Dateien/Contracts/", strings.NewReader(webDAVPropfindBody), depthOne)
	if !strings.Contains(folder, "/Dateien/Contracts/offer.pdf") ||
		!strings.Contains(folder, "<D:getcontentlength>5</D:getcontentlength>") {
		t.Fatalf("folder listing misses offer.pdf: %s", folder)
	}
	// Every translation is accepted, so a language change does not break configured clients.
	for _, path := range []string{"/Dateien/Contracts/offer.pdf", "/Files/Contracts/offer.pdf"} {
		if got := request(http.MethodGet, path, nil, nil); got != "200 OK\noffer" {
			t.Fatalf("GET %s: %s", path, got)
		}
	}
	if got := request("PROPFIND", "/Dateien/", strings.NewReader(webDAVPropfindBody), nil); !strings.HasPrefix(got, "403") ||
		!strings.Contains(got, "propfind-finite-depth") {
		t.Fatalf("PROPFIND without Depth on Files must require a finite depth: %s", got)
	}

	for _, tc := range []struct {
		method string
		path   string
		want   string
		mutate func(*http.Request)
	}{
		{method: "PUT", path: "/Dateien/Contracts/new.pdf", want: "403"},
		{method: "PUT", path: "/Dateien/Contracts/offer.pdf", want: "403"},
		{method: "LOCK", path: "/Dateien/Contracts/offer.pdf", want: "403"},
		{method: "MOVE", path: "/Dateien/Contracts/offer.pdf", want: "403", mutate: func(req *http.Request) {
			req.Header.Set("Destination", webDAVTestURL(tenantx, spacex, "/Inbox/offer.pdf"))
		}},
		{method: "MOVE", path: "/Inbox/scan.pdf", want: "409", mutate: func(req *http.Request) {
			req.Header.Set("Destination", webDAVTestURL(tenantx, spacex, "/Dateien/scan.pdf"))
		}},
		{method: "DELETE", path: "/Dateien/Contracts/offer.pdf", want: "405"},
	} {
		if got := request(tc.method, tc.path, strings.NewReader("x"), tc.mutate); !strings.HasPrefix(got, tc.want) {
			t.Fatalf("%s %s: expected %s, got %s", tc.method, tc.path, tc.want, got)
		}
	}
	if got := request(http.MethodGet, "/Dateien/Contracts/offer.pdf", nil, nil); got != "200 OK\noffer" {
		t.Fatalf("rejected writes changed offer.pdf: %s", got)
	}

	// A document completed through normal filing, without folders, appears in the Files root.
	accountx := harness.mainDB.ReadOnlyConn.Account.Query().
		OnlyX(mainprivacy.DecisionContext(context.Background(), mainprivacy.Allow))
	err := withTenantContext(t, harness, accountx, tenantx, mustTenantDB(t, harness, tenantx.ID), func(
		_ *entmain.Tx,
		_ *enttenant.Tx,
		tenantCtx *ctxx.TenantContext,
	) error {
		// Reload the Space so its edges query this transaction, not the fixture's closed one.
		spaceCtx := ctxx.NewSpaceContext(
			tenantCtx,
			tenantCtx.TTx.Space.Query().Where(space.ID(spacex.ID)).OnlyX(tenantCtx),
		)
		scan := tenantCtx.TTx.File.Query().Where(enttenantfile.Name("scan.pdf")).OnlyX(spaceCtx)
		_, err := filing.NewFilingService(harness.infra.FileSystem()).
			CompleteInboxFile(spaceCtx, scan.PublicID.String())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := request(http.MethodGet, "/Dateien/scan.pdf", nil, nil); got != "200 OK\nscan" {
		t.Fatalf("GET filed document: %s", got)
	}
}

// A credential without upload permission is read-only: it advertises and accepts only reads,
// and its namespace holds only what it may read.
func TestWebDAVReadOnlyCredentialAcceptsOnlyReads(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVProtocolFixtureWithPermissions(
		t,
		newActionTestHarnessWithSaaS(t, true),
		credentialmodel.Permissions{CanReadFiles: true},
	)
	request := func(method, suffix string, mutate func(*http.Request)) *http.Response {
		t.Helper()
		rr := webDAVRequest(t, harness, username, secret, method, webDAVTestURL(tenantx, spacex, suffix), strings.NewReader(webDAVPropfindBody), mutate)
		return rr.Result()
	}
	depthOne := func(req *http.Request) { req.Header.Set("Depth", "1") }

	options := request(http.MethodOptions, "/", nil)
	if options.StatusCode != http.StatusOK || options.Header.Get("Allow") != "OPTIONS, PROPFIND, GET, HEAD" ||
		options.Header.Get("DAV") != "1" {
		t.Fatalf("read-only OPTIONS: %d Allow %q DAV %q",
			options.StatusCode, options.Header.Get("Allow"), options.Header.Get("DAV"))
	}
	root := request("PROPFIND", "/", depthOne)
	rootBody, _ := io.ReadAll(root.Body)
	if root.StatusCode != http.StatusMultiStatus || !strings.Contains(string(rootBody), "/Files/") ||
		strings.Contains(string(rootBody), "Inbox") {
		t.Fatalf("root must list only Files: %d %s", root.StatusCode, rootBody)
	}
	if got := request("PROPFIND", "/Files/", depthOne).StatusCode; got != http.StatusMultiStatus {
		t.Fatalf("PROPFIND empty Files folder: %d", got)
	}
	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{method: "PROPFIND", path: "/Files/missing.pdf", want: http.StatusNotFound},
		{method: "PROPFIND", path: "/Inbox/", want: http.StatusNotFound},
		{method: http.MethodGet, path: "/Inbox/", want: http.StatusNotFound},
		{method: "PUT", path: "/Inbox/scan.pdf", want: http.StatusMethodNotAllowed},
		{method: "PUT", path: "/Files/scan.pdf", want: http.StatusMethodNotAllowed},
		{method: "LOCK", path: "/Files/", want: http.StatusMethodNotAllowed},
		{method: "MOVE", path: "/Files/scan.pdf", want: http.StatusMethodNotAllowed},
	} {
		response := request(tc.method, tc.path, depthOne)
		if response.StatusCode != tc.want {
			t.Fatalf("%s %s: expected %d, got %d", tc.method, tc.path, tc.want, response.StatusCode)
		}
		if tc.want == http.StatusMethodNotAllowed &&
			response.Header.Get("Allow") != "OPTIONS, PROPFIND, GET, HEAD" {
			t.Fatalf("%s %s: unexpected Allow %q", tc.method, tc.path, response.Header.Get("Allow"))
		}
	}
	if got := request("PROPFIND", "/", nil).StatusCode; got != http.StatusForbidden {
		t.Fatalf("PROPFIND / without Depth must require a finite depth, got %d", got)
	}
}

func requireWebDAVS3(t *testing.T, endpoint string) {
	t.Helper()
	conn, err := (&net.Dialer{Timeout: time.Second}).Dial("tcp", endpoint)
	if err != nil {
		t.Skipf("S3 endpoint %s unavailable: %v", endpoint, err)
	}
	_ = conn.Close()
}
