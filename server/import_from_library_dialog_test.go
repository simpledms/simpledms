package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
)

// The dialog only reads whether the Space is empty; the import is ImportFromLibraryCmd.
func TestImportFromLibraryDialogIsAReadOnlyQuery(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "import-library-dialog")
	dialog := h.actions.DocumentType.ImportFromLibraryDialog
	importEndpoint := h.actions.DocumentType.ImportFromLibraryCmd.Endpoint()

	if dialog.TxPolicy() != actionx.TxPolicyReadOnly {
		t.Fatalf("dialog transaction policy = %v, want read-only", dialog.TxPolicy())
	}

	currentURL := route.Browse(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.rootID)
	for _, endpoint := range []string{dialog.Endpoint(), dialog.FormEndpoint()} {
		response := fixture.browserAt(currentURL, endpoint, url.Values{})
		if response.Code != http.StatusOK {
			t.Fatalf("%s returned status %d: %s", endpoint, response.Code, response.Body.String())
		}
		if !strings.Contains(response.Body.String(), `hx-post="`+importEndpoint+`"`) {
			t.Fatalf("%s did not render the import form: %s", endpoint, response.Body.String())
		}
	}
}
