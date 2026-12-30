package server

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/model/main/common/language"
	"github.com/simpledms/simpledms/ui/uix/route"
)

type browseFileListFixture struct {
	*mcpFixture
	invoicesID string
	numberID   int64
}

// newBrowseFileListFixture creates the folder "Notes" with one file with a number and one
// without, and an empty folder.
func newBrowseFileListFixture(
	t *testing.T, h *actionTestHarness, suffix string,
) *browseFileListFixture {
	t.Helper()
	fixture := &browseFileListFixture{mcpFixture: newMCPFixtureWithWrites(t, h, suffix)}
	if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		spacex := tc.TTx.Space.Query().Where(space.Name("MCP " + suffix)).OnlyX(tc)
		spacex = spacex.Update().SetIsFolderMode(true).SaveX(tc)
		sc := ctxx.NewSpaceContext(tc, spacex)
		notes := createDirectoryForTest(sc, sc.SpaceRootDir().ID, "Notes")
		fixture.invoicesID = notes.PublicID.String()
		createDirectoryForTest(sc, sc.SpaceRootDir().ID, "Discounts 20%d")
		number := sc.TTx.Property.Create().SetSpaceID(spacex.ID).
			SetName("Quantity").SetType(fieldtype.Number).SaveX(sc)
		fixture.numberID = number.ID
		matching := createRegularFileForTest(sc, notes.ID, "matching.pdf")
		createRegularFileForTest(sc, notes.ID, "other.pdf")
		sc.TTx.FilePropertyAssignment.Create().SetSpaceID(spacex.ID).
			SetFileID(matching.Data.ID).SetPropertyID(number.ID).SetNumberValue(7).SaveX(sc)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func (qq *browseFileListFixture) list(t *testing.T, query url.Values) string {
	t.Helper()
	rr := qq.browserAt(
		route.Browse(qq.tenant.PublicID.String(), qq.spaceID, qq.rootID)+"?"+query.Encode(),
		qq.h.actions.Browse.ListDirPartial.Endpoint(),
		url.Values{"CurrentDirID": {qq.rootID}},
	)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
	}
	return rr.Body.String()
}

func TestFieldFilterFindsFilesInSubfolders(t *testing.T) {
	fixture := newBrowseFileListFixture(t, newActionTestHarness(t), "field-filter")

	filtered := fixture.list(t, url.Values{
		"properties[0].id":       {strconv.FormatInt(fixture.numberID, 10)},
		"properties[0].operator": {"equals"},
		"properties[0].value":    {"7"},
	})
	if !strings.Contains(filtered, "matching.pdf") || strings.Contains(filtered, "other.pdf") {
		t.Error("field filter must list exactly the matching file of the subfolder")
	}

	// Selecting a field without entering a value must not change the list yet.
	pending := fixture.list(t, url.Values{
		"properties[0].id": {strconv.FormatInt(fixture.numberID, 10)},
	})
	if !strings.Contains(pending, "Notes") || strings.Contains(pending, "matching.pdf") {
		t.Error("field without a value must keep the folder listing")
	}
}

func TestFileListShowsNamesUnchangedAndCountsTranslated(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newBrowseFileListFixture(t, h, "list-names")
	setAccountLanguage(t, h, fixture.mcpFixture, language.German)

	body := fixture.list(t, nil)
	assertContains(t, body, "Notes")
	assertContains(t, body, "Discounts 20%d")
	assertContains(t, body, "2 Dateien")
	assertContains(t, body, "Leerer Ordner")
}

func TestMoveMessageNamesNewlyCreatedFolder(t *testing.T) {
	h := newActionTestHarness(t)

	for name, endpoint := range map[string]string{
		"files": h.actions.Browse.MoveFileCmd.Endpoint(),
		"inbox": h.actions.Inbox.MoveFileCmd.Endpoint(),
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newBrowseFileListFixture(t, h, "move-message-"+name)
			rr := fixture.browserAt(
				route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID),
				endpoint,
				url.Values{
					"FileID":        {fixture.fileID},
					"CurrentDirID":  {fixture.invoicesID},
					"NewFolderName": {"October"},
					"Name":          {"moved.txt"},
				},
			)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
			}
			assertContains(t, rr.Body.String(), "Moved to «October».")
		})
	}
}

func TestFileListSortsNamesAlphabetically(t *testing.T) {
	h := newActionTestHarness(t)
	f := newBrowseFileListFixture(t, h, "alphabet")
	if err := withTenantContext(t, h, f.account, f.tenant, f.db, func(_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext) error {
		sc := ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().Where(space.Name("MCP alphabet")).OnlyX(tc))
		for _, name := range []string{"Zebra.pdf", "Äpfel.pdf", "abend.pdf"} {
			createRegularFileForTest(sc, sc.SpaceRootDir().ID, name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	body := f.list(t, url.Values{"sort_by": {"name"}})
	a, b, c := strings.Index(body, "abend.pdf"), strings.Index(body, "Äpfel.pdf"), strings.Index(body, "Zebra.pdf")
	if a < 0 || b <= a || c <= b {
		t.Fatalf("expected abend, Äpfel, Zebra in order, got positions %d, %d, %d", a, b, c)
	}
}
