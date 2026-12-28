package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	enttenantfile "github.com/simpledms/simpledms/db/enttenant/file"
	tenantprivacy "github.com/simpledms/simpledms/db/enttenant/privacy"
)

// Scanners reuse file names, so a second scan must arrive although the first one still waits in
// the Inbox.
func TestWebDAVPutWithUsedNameCreatesNumberedFile(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	putURL := webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf")

	for _, content := range []string{"first scan", "second scan", "third scan"} {
		response := webDAVRequest(
			t, harness, username, secret, "PUT", putURL, strings.NewReader(content), nil,
		)
		if response.Code != http.StatusCreated {
			t.Fatalf("%s: expected created, got %d: %s", content, response.Code, response.Body)
		}
	}
	assertWebDAVInboxNames(t, harness, tenantx.ID, "scan (2).pdf", "scan (3).pdf", "scan.pdf")
}

// A client that didn't get the response of a finished upload sends the same file again.
func TestWebDAVRepeatedPutOfSameContentCreatesNoDuplicate(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	putURL := webDAVTestURL(tenantx, spacex, "/Inbox/scan.tmp")

	for range 2 {
		response := webDAVRequest(
			t, harness, username, secret, "PUT", putURL, strings.NewReader("same scan"), nil,
		)
		if response.Code != http.StatusCreated {
			t.Fatalf("expected created, got %d: %s", response.Code, response.Body)
		}
	}
	assertWebDAVInboxNames(t, harness, tenantx.ID, "scan.tmp")
	ctx := tenantprivacy.DecisionContext(context.Background(), tenantprivacy.Allow)
	tenantDB := mustTenantDB(t, harness, tenantx.ID)
	if count := tenantDB.ReadOnlyConn.StoredFile.Query().CountX(ctx); count != 1 {
		t.Fatalf("expected the repeated upload to be removed, got %d stored files", count)
	}

	// the client can still give the file its final name
	move := webDAVRequest(
		t, harness, username, secret, "MOVE", putURL, nil, func(req *http.Request) {
			req.Header.Set("Destination", webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf"))
		},
	)
	if move.Code != http.StatusCreated {
		t.Fatalf("expected MOVE created, got %d: %s", move.Code, move.Body)
	}
	assertWebDAVInboxNames(t, harness, tenantx.ID, "scan.pdf")
}

// The client sends the file again until it gets a response, also if one of the attempts breaks off.
func TestWebDAVInterruptedRepeatedPutCreatesNoDuplicate(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	putURL := webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf")
	const content = "same scan"
	put := func() int {
		return webDAVRequest(
			t, harness, username, secret, "PUT", putURL, strings.NewReader(content), nil,
		).Code
	}
	if code := put(); code != http.StatusCreated {
		t.Fatalf("first upload: status = %d, want 201", code)
	}

	// Only a real connection cancels the request context when it breaks off.
	isDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		defer close(isDone)
		harness.router.ServeHTTP(rw, req)
	}))
	t.Cleanup(server.Close)
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	target := httptest.NewRequest(http.MethodPut, putURL, nil)
	target.SetBasicAuth(username, secret)
	_, err = fmt.Fprintf(
		conn,
		"PUT %s HTTP/1.1\r\nHost: %s\r\nAuthorization: %s\r\nContent-Length: %d\r\n\r\n%s",
		target.URL.RequestURI(), target.Host, target.Header.Get("Authorization"), len(content),
		content[:4],
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-isDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the interrupted upload did not end")
	}

	if code := put(); code != http.StatusCreated {
		t.Fatalf("repeated upload: status = %d, want 201", code)
	}
	assertWebDAVInboxNames(t, harness, tenantx.ID, "scan.pdf")
}

func assertWebDAVInboxNames(
	t *testing.T,
	harness *actionTestHarness,
	tenantID int64,
	want ...string,
) {
	t.Helper()
	ctx := tenantprivacy.DecisionContext(context.Background(), tenantprivacy.Allow)
	got := mustTenantDB(t, harness, tenantID).ReadOnlyConn.File.Query().
		Where(enttenantfile.IsInInbox(true), enttenantfile.IsDirectory(false)).
		Select(enttenantfile.FieldName).
		StringsX(ctx)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("expected Inbox files %q, got %q", want, got)
	}
}
