package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/entmain/account"
	"github.com/simpledms/simpledms/db/enttenant"
	enttenantfile "github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/cookiex"
)

// A file transferred to another Space's Inbox no longer belongs to the uploading Space, so its
// alias must not keep a later upload to the same DAV path in conflict.
func TestWebDAVPutAfterInboxTransferAcceptsSamePath(t *testing.T) {
	harness, tenantx, spacex, username, secret := newWebDAVS3ProtocolFixture(t)
	putURL := webDAVTestURL(tenantx, spacex, "/Inbox/scan.pdf")
	first := webDAVRequest(t, harness, username, secret, "PUT", putURL,
		strings.NewReader("first scan"), nil)
	if first.Code != http.StatusCreated {
		t.Fatalf("expected first PUT created, got %d: %s", first.Code, first.Body.String())
	}

	owner := harness.mainDB.ReadOnlyConn.Account.Query().
		Where(account.EmailEQ(entx.NewCIText("webdav-owner@example.com"))).
		OnlyX(context.Background())
	tenantDB := mustTenantDB(t, harness, tenantx.ID)
	var destination *enttenant.Space
	var uploaded *enttenant.File
	var currentURL string
	if err := withTenantContext(t, harness, owner, tenantx, tenantDB, func(
		_ *entmain.Tx,
		_ *enttenant.Tx,
		tenantCtx *ctxx.TenantContext,
	) error {
		createSpaceViaCmd(t, harness.actions, tenantCtx, "Receiving Inbox")
		destination = tenantCtx.TTx.Space.Query().
			Where(space.Name("Receiving Inbox")).
			OnlyX(tenantCtx)
		destination = tenantCtx.TTx.Space.UpdateOne(destination).
			SetAcceptsInboxTransfers(true).
			SaveX(tenantCtx)
		// Reload the Space so its edge queries run in this transaction.
		sourceCtx := ctxx.NewSpaceContext(tenantCtx, tenantCtx.TTx.Space.GetX(tenantCtx, spacex.ID))
		uploaded = tenantCtx.TTx.File.Query().
			Where(enttenantfile.SpaceID(spacex.ID), enttenantfile.Name("scan.pdf")).
			OnlyX(sourceCtx)
		currentURL = route.BrowseFile(
			tenantx.PublicID.String(),
			spacex.PublicID.String(),
			sourceCtx.SpaceRootDir().PublicID.String(),
			uploaded.PublicID.String(),
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	form := url.Values{
		"FileID":             {uploaded.PublicID.String()},
		"DestinationSpaceID": {destination.PublicID.String()},
	}
	req := httptest.NewRequest(
		http.MethodPost,
		harness.actions.Inbox.TransferFileCmd.Endpoint(),
		strings.NewReader(form.Encode()),
	)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", currentURL)
	session := createSessionForAccountForRulesTest(t, harness, owner.ID)
	req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: session})
	transferred := httptest.NewRecorder()
	harness.router.ServeHTTP(transferred, req)
	if transferred.Code != http.StatusOK ||
		!strings.Contains(transferred.Header().Get("HX-Trigger"), event.FileMoved.String()) {
		t.Fatalf("transfer response: %d %s", transferred.Code, transferred.Body.String())
	}

	second := webDAVRequest(t, harness, username, secret, "PUT", putURL,
		strings.NewReader("second scan"), nil)
	if second.Code != http.StatusCreated {
		t.Fatalf("expected PUT after transfer created, got %d: %s",
			second.Code, second.Body.String())
	}
	ctx := webDAVRaceInspectionContext()
	if count := tenantDB.ReadOnlyConn.File.Query().
		Where(enttenantfile.SpaceID(spacex.ID), enttenantfile.Name("scan.pdf")).
		CountX(ctx); count != 1 {
		t.Fatalf("expected one new upload in the source Inbox, got %d", count)
	}
	if got := tenantDB.ReadOnlyConn.File.GetX(ctx, uploaded.ID); got.SpaceID != destination.ID {
		t.Fatalf("transferred file left the destination Space: %d", got.SpaceID)
	}
}
