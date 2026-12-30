package server

import (
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/uix/route"
)

// A bookmark can name a tag, a document type or a field that was deleted since. The filters cannot
// show or remove such a filter, so it must not empty the list.
func TestFiltersOnDeletedMetadataAreIgnored(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "deleted-filters")
	documentTypeInSpace(t, h, fixture, func(sc *ctxx.SpaceContext) {
		createRegularFileForTest(sc, sc.SpaceRootDir().ID, "listed.pdf")
	})
	page := route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID)

	for name, query := range map[string]string{
		"no filter":     "",
		"tag":           "?tag_ids=4711",
		"document type": "?document_type_id=4711",
	} {
		t.Run(name, func(t *testing.T) {
			list := fixture.browserAt(
				page+query,
				h.actions.Browse.ListDirPartial.Endpoint()+"?hx-target=%23fileList",
				url.Values{"CurrentDirID": {fixture.rootID}},
			).Body.String()
			if !strings.Contains(list, "listed.pdf") {
				t.Error("the list leaves out the file")
			}
		})
	}
}
