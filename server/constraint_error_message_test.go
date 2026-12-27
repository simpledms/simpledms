package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/ui/uix/route"
)

func TestDatabaseConflictsExplainWhatTheUserCanDo(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "constraint-messages")
	createField := func() *httptest.ResponseRecorder {
		return fixture.browserAt(
			route.ManageProperties(fixture.tenant.PublicID.String(), fixture.spaceID),
			h.actions.Property.CreatePropertyCmd.Endpoint(),
			url.Values{"Name": {"Invoice number"}, "Type": {fieldtype.Text.String()}},
		)
	}

	if response := createField(); response.Code != http.StatusOK {
		t.Fatalf("create field: status %d: %s", response.Code, response.Body.String())
	}
	assertErrorSnackbar(
		t, createField(), http.StatusBadRequest, "An entry with this name already exists.",
	)
}
