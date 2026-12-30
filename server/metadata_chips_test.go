package server

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/tenant/library"
	"github.com/simpledms/simpledms/ui/uix/route"
)

var (
	metadataChip = regexp.MustCompile(
		`(?s)hx-post="([^"]+)"[^>]*hx-vals="([^"]+)"[^>]*>\s*<div[^>]*>\s*<label[^>]*>(.*?)</label>`,
	)
	metadataChipMarkup = regexp.MustCompile(`(?s)<i .*?</i>|<[^>]*>`)
)

// Chips can be clicked twice, or after somebody else has changed the file. A chip must then do what
// it showed when it was clicked, instead of switching back.
func TestMetadataChipsSendTheStateTheyOffer(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "metadata-chips")
	if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		spacex := tc.TTx.Space.Query().Where(space.PublicID(entx.NewCIText(fixture.spaceID))).OnlyX(tc)
		return library.NewService().ImportBuiltinDocumentTypes(
			ctxx.NewSpaceContext(tc, spacex), []string{library.BuiltinTemplates()[0].Key},
		)
	}); err != nil {
		t.Fatal(err)
	}

	currentURL := route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID)
	click := func(label string) {
		t.Helper()
		shown := fixture.browserAt(
			currentURL, h.actions.Browse.FileAttributesPartial.Endpoint(),
			url.Values{"FileID": {fixture.fileID}},
		)
		chips := metadataChip.FindAllStringSubmatch(shown.Body.String(), -1)
		index := slices.IndexFunc(chips, func(chip []string) bool {
			return strings.TrimSpace(metadataChipMarkup.ReplaceAllString(chip[3], "")) == label
		})
		if index == -1 {
			t.Fatalf("no chip %q: %s", label, shown.Body)
		}
		var values map[string]any
		if err := json.Unmarshal([]byte(html.UnescapeString(chips[index][2])), &values); err != nil {
			t.Fatal(err)
		}
		form := url.Values{}
		for name, value := range values {
			form.Set(name, fmt.Sprint(value))
		}
		for range 2 {
			if rr := fixture.browserAt(currentURL, chips[index][1], form); rr.Code != http.StatusOK {
				t.Fatalf("click on %q: status %d: %s", label, rr.Code, rr.Body)
			}
		}
	}
	server := httptest.NewServer(h.router)
	t.Cleanup(server.Close)
	client := fixture.connect(t, server.URL+"/mcp")
	state := func() (string, int) {
		t.Helper()
		filex := callMCP(t, client, "get_file", map[string]any{"file_id": fixture.fileID})
		name := ""
		if documentType, ok := filex["document_type"].(map[string]any); ok {
			name = documentType["name"].(string)
		}
		return name, len(filex["direct_tags"].([]any))
	}

	for _, step := range []struct {
		chip         string
		documentType string
		tags         int
	}{
		{"Invoice", "Invoice", 0},
		{"Paid", "Invoice", 1},
		{"Paid", "Invoice", 0},
		{"Invoice", "", 0},
	} {
		click(step.chip)
		if documentType, tags := state(); documentType != step.documentType || tags != step.tags {
			t.Fatalf("after two clicks on %q: document type %q, %d tags, want %q and %d",
				step.chip, documentType, tags, step.documentType, step.tags)
		}
	}
}
