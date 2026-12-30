package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestWebDAVNumbersKeepNamesValid(t *testing.T) {
	longName := strings.Repeat("ä", 125)

	for name, tc := range map[string]struct{ filename, want string }{
		// Its name would exceed the 255 bytes of a file name, so it could not be filed.
		"long name": {longName + ".pdf", strings.Repeat("ä", 123) + " (2).pdf"},
		"dot file":  {".DS_Store", ".DS_Store (2)"},
	} {
		t.Run(name, func(t *testing.T) {
			harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
			putURL := webDAVTestURL(tenantx, spacex, "/Inbox/"+url.PathEscape(tc.filename))
			for _, content := range []string{"first", "second"} {
				response := webDAVRequest(
					t, harness, username, secret, "PUT", putURL, strings.NewReader(content), nil,
				)
				if response.Code != http.StatusCreated {
					t.Fatalf("%s: expected created, got %d: %s", content, response.Code, response.Body)
				}
			}
			want := []string{tc.filename, tc.want}
			slices.Sort(want)
			assertWebDAVInboxNames(t, harness, tenantx.ID, want...)
		})
	}
}

// Names that differ only in spaces cannot be told apart in a list.
func TestWebDAVStoresNamesWithoutSurroundingSpaces(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	for _, filename := range []string{"scan.pdf", "scan.pdf ", " bill.pdf"} {
		putURL := webDAVTestURL(tenantx, spacex, "/Inbox/"+url.PathEscape(filename))
		put := webDAVRequest(
			t, harness, username, secret, "PUT", putURL, strings.NewReader(filename), nil,
		)
		if put.Code != http.StatusCreated {
			t.Fatalf("%q: expected created, got %d: %s", filename, put.Code, put.Body)
		}
	}
	assertWebDAVInboxNames(t, harness, tenantx.ID, "bill.pdf", "scan (2).pdf", "scan.pdf")
}

// After a repeated name, the path belongs to the numbered file.
func TestWebDAVMoveToOwnNameKeepsIt(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	putURL := webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf")
	for _, content := range []string{"first scan", "second scan"} {
		webDAVRequest(t, harness, username, secret, "PUT", putURL, strings.NewReader(content), nil)
	}

	move := webDAVRequest(
		t, harness, username, secret, "MOVE", putURL, nil, func(req *http.Request) {
			req.Header.Set("Destination", webDAVTestURL(tenantx, spacex, "/Inbox/scan%20(2).pdf"))
		},
	)
	if move.Code != http.StatusCreated {
		t.Fatalf("expected MOVE created, got %d: %s", move.Code, move.Body)
	}
	assertWebDAVInboxNames(t, harness, tenantx.ID, "scan (2).pdf", "scan.pdf")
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
