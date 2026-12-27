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
	"github.com/simpledms/simpledms/db/enttenant/documenttype"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
)

func TestDocumentTypeNamesAreUniqueInSpace(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "document-type-names")
	page := route.ManageDocumentTypes(fixture.tenant.PublicID.String(), fixture.spaceID)
	create := func(name string) (int, string) {
		response := fixture.browserAt(
			page, h.actions.DocumentType.CreateCmd.Endpoint(), url.Values{"Name": {name}},
		)
		return response.Code, response.Body.String()
	}

	if status, body := create("Invoice"); status != http.StatusOK {
		t.Fatalf("create: %d %s", status, body)
	}
	if status, body := create("Invoice"); status != http.StatusBadRequest ||
		!strings.Contains(body, "Document type «Invoice» already exists.") {
		t.Fatalf("create repeated name: %d %s", status, body)
	}
	if status, body := create("Receipt"); status != http.StatusOK {
		t.Fatalf("create other name: %d %s", status, body)
	}

	var receiptID int64
	documentTypeInSpace(t, h, fixture, func(sc *ctxx.SpaceContext) {
		receiptID = sc.Space.QueryDocumentTypes().
			Where(documenttype.Name("Receipt")).OnlyIDX(sc)
	})
	rename := func(name string) (int, string) {
		response := fixture.browserAt(page, h.actions.DocumentType.RenameCmd.Endpoint(), url.Values{
			"ID": {strconv.FormatInt(receiptID, 10)}, "NewName": {name},
		})
		return response.Code, response.Body.String()
	}
	if status, body := rename("Invoice"); status != http.StatusBadRequest ||
		!strings.Contains(body, "Document type «Invoice» already exists.") {
		t.Fatalf("rename to repeated name: %d %s", status, body)
	}
	if status, body := rename("Receipt"); status != http.StatusOK {
		t.Fatalf("keep name: %d %s", status, body)
	}
}

func TestAddFieldAttributeDialogOffersOnlyFieldsNotYetAdded(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "field-attribute-dialog")
	page := route.ManageDocumentTypes(fixture.tenant.PublicID.String(), fixture.spaceID)
	var documentTypeID, propertyID int64
	documentTypeInSpace(t, h, fixture, func(sc *ctxx.SpaceContext) {
		documentTypeID = sc.TTx.DocumentType.Create().SetSpaceID(sc.Space.ID).
			SetName("Invoice").SaveX(sc).ID
	})
	dialog := func() string {
		t.Helper()
		response := fixture.browserAt(
			page,
			h.actions.DocumentType.AddPropertyAttributeCmd.FormEndpointWithParams(
				actionx.ResponseWrapperDialog, "",
			),
			url.Values{"DocumentTypeID": {strconv.FormatInt(documentTypeID, 10)}},
		)
		if response.Code != http.StatusOK {
			t.Fatalf("dialog: %d %s", response.Code, response.Body.String())
		}
		return response.Body.String()
	}
	assertEmpty := func(body string) {
		t.Helper()
		if !strings.Contains(body, "Manage fields") || strings.Contains(body, `type="submit"`) {
			t.Fatalf("empty dialog lacks the link to the fields or has a submit button: %s", body)
		}
	}

	assertEmpty(dialog())

	documentTypeInSpace(t, h, fixture, func(sc *ctxx.SpaceContext) {
		propertyID = sc.TTx.Property.Create().SetSpaceID(sc.Space.ID).SetName("Total").
			SetType(fieldtype.Number).SaveX(sc).ID
	})
	if body := dialog(); !strings.Contains(body, "Total") {
		t.Fatalf("dialog lacks the field: %s", body)
	}

	response := fixture.browserAt(
		page,
		h.actions.DocumentType.AddPropertyAttributeCmd.Endpoint(),
		url.Values{
			"DocumentTypeID": {strconv.FormatInt(documentTypeID, 10)},
			"PropertyID":     {strconv.FormatInt(propertyID, 10)},
		},
	)
	if response.Code != http.StatusOK {
		t.Fatalf("add field: %d %s", response.Code, response.Body.String())
	}
	assertEmpty(dialog())
}

func documentTypeInSpace(
	t *testing.T, h *actionTestHarness, fixture *mcpFixture, fn func(sc *ctxx.SpaceContext),
) {
	t.Helper()
	if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		fn(ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().
			Where(space.PublicID(entx.NewCIText(fixture.spaceID))).OnlyX(tc)))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
