package server

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/privacy"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/cookiex"
)

// Links can open an Inbox file in Files. Its new folder shows only filed documents.
func TestMovingInboxFileInFilesFilesIt(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "move-inbox-file")
	ctx := privacy.DecisionContext(context.Background(), privacy.Allow)
	fixture.db.ReadWriteConn.Space.Update().SetIsFolderMode(true).ExecX(ctx)

	rr := fixture.browserAt(
		route.BrowseFile(
			fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID, fixture.fileID,
		),
		h.actions.Browse.MoveFileCmd.Endpoint(),
		url.Values{
			"FileID":        {fixture.fileID},
			"CurrentDirID":  {fixture.rootID},
			"NewFolderName": {"Contracts"},
			"Name":          {"contract.txt"},
		},
	)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, rr.Body)
	}
	assertContains(t, rr.Body.String(), "Moved to «Contracts».")
	filex := fixture.db.ReadOnlyConn.File.Query().
		Where(file.PublicID(entx.NewCIText(fixture.fileID))).WithParent().OnlyX(ctx)
	if filex.IsInInbox || filex.Edges.Parent.Name != "Contracts" {
		t.Errorf("in Inbox = %t, folder %q", filex.IsInInbox, filex.Edges.Parent.Name)
	}
}

// More folders load at the end of the list, for example of a search with many results.
func TestMoveDialogLoadsMoreResultsOfTheSameSearch(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newBrowseFileListFixture(t, h, "move-search")
	if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		sc := ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().
			Where(space.PublicID(entx.NewCIText(fixture.spaceID))).OnlyX(tc))
		notes := tc.TTx.File.Query().
			Where(file.PublicID(entx.NewCIText(fixture.invoicesID))).OnlyX(sc)
		createDirectoryForTest(sc, notes.ID, "Suppliers")
		for number := range 60 {
			createDirectoryForTest(sc, notes.ID, fmt.Sprintf("Customer %02d", number))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	load := func(endpoint, target string, form url.Values) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Target", target)
		req.Header.Set("HX-Current-URL", route.Browse(
			fixture.tenant.PublicID.String(), fixture.spaceID, fixture.invoicesID,
		))
		req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: fixture.session})
		rr := httptest.NewRecorder()
		h.router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rr.Code, rr.Body)
		}
		return html.UnescapeString(rr.Body.String())
	}

	first := load(h.actions.Browse.MoveFileCmd.FormEndpoint(), "filesList", url.Values{
		"FileID": {fixture.fileID}, "CurrentDirID": {fixture.invoicesID}, "SearchQuery": {"customer"},
	})
	more := regexp.MustCompile(
		`hx-post="([^"]*offset=50)"\s+hx-vals="(\{.*\})"\s+hx-target="#([^"]+)"`,
	).FindStringSubmatch(first)
	if more == nil {
		t.Fatalf("the list does not load more folders: %s", first)
	}
	var values map[string]string
	if err := json.Unmarshal([]byte(more[2]), &values); err != nil {
		t.Fatal(err)
	}
	form := url.Values{}
	for name, value := range values {
		form.Set(name, value)
	}

	second := load(more[1], more[3], form)
	for number := range 60 {
		name := fmt.Sprintf("Customer %02d", number)
		if strings.Contains(first, name) == strings.Contains(second, name) {
			t.Errorf("%q is in both parts of the result or in none", name)
		}
	}
	for _, other := range []string{"Suppliers", "Parent folder"} {
		if strings.Contains(second, other) {
			t.Errorf("the second part has %q", other)
		}
	}
}

// Older versions accepted names of spaces, which users must be able to replace.
func TestRenameDialogOpensForBlankName(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "rename-blank")

	rr := fixture.browserAt(
		route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID),
		h.actions.Browse.RenameFileCmd.FormEndpointWithParams(actionx.ResponseWrapperDialog, ""),
		url.Values{"FileID": {fixture.fileID}, "NewName": {" "}},
	)
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, rr.Body)
	}
	assertContains(t, rr.Body.String(), "Rename file")
}
