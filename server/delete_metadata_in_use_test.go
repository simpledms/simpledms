package server

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/filepropertyassignment"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/enttenant/tagassignment"
	"github.com/simpledms/simpledms/model/main/common/attributetype"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
	"github.com/simpledms/simpledms/ui/uix/route"
)

// Metadata that files still use can be deleted. It is then removed from all files, including files
// in the Trash, and the files themselves stay.
func TestDeletingMetadataRemovesItFromFiles(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "delete-metadata")
	inSpace := func(fn func(sc *ctxx.SpaceContext)) {
		t.Helper()
		if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
			_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
		) error {
			fn(ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().
				Where(space.Name("MCP delete-metadata")).OnlyX(tc)))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	var fileIDs []int64
	var documentTypeID, propertyID, groupID, tagID, otherTagID int64
	inSpace(func(sc *ctxx.SpaceContext) {
		documentTypeID = sc.TTx.DocumentType.Create().SetSpaceID(sc.Space.ID).SetName("Invoice").
			SaveX(sc).ID
		propertyID = sc.TTx.Property.Create().SetSpaceID(sc.Space.ID).SetName("Total").
			SetType(fieldtype.Number).SaveX(sc).ID
		groupID = sc.TTx.Tag.Create().SetSpaceID(sc.Space.ID).SetName("Status").
			SetType(tagtype.Group).SaveX(sc).ID
		tagID = sc.TTx.Tag.Create().SetSpaceID(sc.Space.ID).SetName("Open").
			SetType(tagtype.Simple).SetGroupID(groupID).SaveX(sc).ID
		otherTagID = sc.TTx.Tag.Create().SetSpaceID(sc.Space.ID).SetName("Urgent").
			SetType(tagtype.Simple).SaveX(sc).ID
		sc.TTx.Attribute.Create().SetSpaceID(sc.Space.ID).SetDocumentTypeID(documentTypeID).
			SetType(attributetype.Field).SetPropertyID(propertyID).SaveX(sc)
		sc.TTx.Attribute.Create().SetSpaceID(sc.Space.ID).SetDocumentTypeID(documentTypeID).
			SetType(attributetype.Tag).SetName("Status").SetTagID(groupID).SaveX(sc)

		for _, name := range []string{"filed.pdf", "deleted.pdf"} {
			filex := createRegularFileForTest(sc, sc.SpaceRootDir().ID, name).Data.Update().
				SetDocumentTypeID(documentTypeID).SaveX(sc)
			fileIDs = append(fileIDs, filex.ID)
			sc.TTx.FilePropertyAssignment.Create().SetSpaceID(sc.Space.ID).SetFileID(filex.ID).
				SetPropertyID(propertyID).SetNumberValue(7).SaveX(sc)
			for _, id := range []int64{tagID, otherTagID} {
				sc.TTx.TagAssignment.Create().SetSpaceID(sc.Space.ID).SetFileID(filex.ID).
					SetTagID(id).SaveX(sc)
			}
			if name == "deleted.pdf" {
				sc.TTx.File.DeleteOneID(filex.ID).ExecX(sc)
			}
		}
	})

	tenantID := fixture.tenant.PublicID.String()
	deleteEntry := func(currentURL, endpoint, idField string, id int64) {
		t.Helper()
		response := fixture.browserAt(
			currentURL, endpoint, url.Values{idField: {strconv.FormatInt(id, 10)}},
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", response.Code, response.Body.String())
		}
	}

	t.Run("field", func(t *testing.T) {
		deleteEntry(route.ManageProperties(tenantID, fixture.spaceID),
			h.actions.Property.DeletePropertyCmd.Endpoint(), "PropertyID", propertyID)
		inSpace(func(sc *ctxx.SpaceContext) {
			if sc.TTx.FilePropertyAssignment.Query().
				Where(filepropertyassignment.PropertyID(propertyID)).ExistX(sc) {
				t.Error("files still have a value for the deleted field")
			}
		})
	})
	t.Run("tag group", func(t *testing.T) {
		deleteEntry(route.ManageTags(tenantID, fixture.spaceID),
			h.actions.Tagging.DeleteTagCmd.Endpoint(), "TagID", groupID)
		inSpace(func(sc *ctxx.SpaceContext) {
			if ids := sc.TTx.Tag.Query().IDsX(sc); len(ids) != 1 || ids[0] != otherTagID {
				t.Errorf("remaining tags = %v, want only the tag outside the group", ids)
			}
			if got := sc.TTx.TagAssignment.Query().
				Where(tagassignment.TagID(otherTagID)).CountX(sc); got != len(fileIDs) {
				t.Errorf("other tag is assigned to %d files, want %d", got, len(fileIDs))
			}
		})
	})
	t.Run("document type", func(t *testing.T) {
		deleteEntry(route.ManageDocumentTypes(tenantID, fixture.spaceID),
			h.actions.DocumentType.DeleteCmd.Endpoint(), "ID", documentTypeID)
		inSpace(func(sc *ctxx.SpaceContext) {
			for _, fileID := range fileIDs {
				filex := sc.TTx.File.GetX(schema.SkipSoftDelete(sc), fileID)
				if filex.DocumentTypeID != 0 {
					t.Errorf("file %q still has the deleted document type", filex.Name)
				}
			}
		})
	})
}
