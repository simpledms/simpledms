package server

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/filesource"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/e"
)

// Every filed name is unique per folder, also in Spaces without folder mode, which keep all files
// in the root folder. Users learn this before the file is uploaded.
func TestTakenFilenameIsNamedBeforeUploadAndOnRename(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "file-names")
	var otherFileID string
	documentTypeInSpace(t, h, fixture, func(sc *ctxx.SpaceContext) {
		rootID := sc.SpaceRootDir().ID
		createRegularFileForTest(sc, rootID, "contract.pdf")
		otherFileID = createRegularFileForTest(sc, rootID, "other.pdf").Data.PublicID.String()

		prepare := func(name string, isInInbox bool) error {
			_, err := h.infra.FileSystem().PrepareFileUploadWithSource(
				sc, name, rootID, isInInbox, filesource.WebInterface,
			)
			return err
		}
		var httpErr *e.HTTPError
		err := prepare("contract.pdf", false)
		if !errors.As(err, &httpErr) || httpErr.Message() != "«contract.pdf» already exists." {
			t.Errorf("taken name: %v", err)
		}
		if err := prepare("contract.pdf", true); err != nil {
			t.Errorf("same name in the Inbox: %v", err)
		}
		if err := prepare("new.pdf", false); err != nil {
			t.Errorf("free name: %v", err)
		}
		err = prepare("a:b.pdf", false)
		if !errors.As(err, &httpErr) || !strings.Contains(httpErr.Message(), `/ \ : * ? " < > |`) {
			t.Errorf("forbidden character: %v", err)
		}
	})

	response := fixture.browserAt(
		route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID),
		h.actions.Browse.RenameFileCmd.Endpoint(),
		url.Values{"FileID": {otherFileID}, "NewFilename": {"contract.pdf"}},
	)
	if response.Code != http.StatusConflict ||
		!strings.Contains(response.Body.String(), "«contract.pdf» already exists.") {
		t.Fatalf("rename: %d %s", response.Code, response.Body.String())
	}
}

func TestChangedFilterKeepsOpenFileInURL(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "filter-open-file")
	tenantID := fixture.tenant.PublicID.String()
	openFile := route.BrowseFile(tenantID, fixture.spaceID, fixture.rootID, fixture.fileID)

	browse := h.actions.Browse
	for endpoint, form := range map[string]url.Values{
		browse.ToggleTagFilterCmd.Endpoint():          {"TagID": {"1"}},
		browse.ToggleDocumentTypeFilterCmd.Endpoint(): {"DocumentTypeID": {"1"}},
		browse.TogglePropertyFilterCmd.Endpoint():     {"PropertyID": {"1"}},
		browse.ToggleFileTypeFilterCmd.Endpoint():     {"FileType": {".pdf"}},
		browse.ResetFiltersCmd.Endpoint():             {},
	} {
		form.Set("CurrentDirID", fixture.rootID)
		response := fixture.browserAt(openFile+"?q=invoice", endpoint, form)
		location, err := url.Parse(response.Header().Get("HX-Replace-Url"))
		if err != nil || location.Path != openFile || location.Query().Get("q") != "invoice" {
			t.Errorf("%s: status %d, URL %q", endpoint, response.Code, location)
		}
	}
}
