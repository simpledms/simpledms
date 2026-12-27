package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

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
