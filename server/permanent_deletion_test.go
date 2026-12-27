package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/fileversion"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/model/main/common/tenantrole"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
	"github.com/simpledms/simpledms/ui/uix/route"
)

type permanentDeletionFixture struct {
	*mcpFixture
	t *testing.T
	h *actionTestHarness
	// public IDs
	trashedFileID, otherTrashedFileID, keptFileID string
	// a Space with one trashed file
	otherSpaceID string
}

func newPermanentDeletionFixture(t *testing.T) *permanentDeletionFixture {
	t.Helper()
	h := newActionTestHarness(t)
	h.router.RegisterPage(
		route.OrganizationSettingsRoute(), h.actions.Dashboard.OrganizationSettingsPage.Handler,
	)
	h.router.RegisterPage(route.TrashRoute(), h.actions.Trash.TrashRootPage.Handler)
	h.router.RegisterPage(
		route.TrashRouteWithSelection(), h.actions.Trash.TrashWithSelectionPage.Handler,
	)
	f := &permanentDeletionFixture{
		mcpFixture: newMCPFixtureWithWrites(t, h, "permanent-deletion"),
		t:          t,
		h:          h,
	}
	f.inTenant(func(tc *ctxx.TenantContext) {
		createSpaceViaCmd(t, h.actions, tc, "Other")
		otherSpace := tc.TTx.Space.Query().Where(space.Name("Other")).OnlyX(tc)
		f.otherSpaceID = otherSpace.PublicID.String()
		sc := ctxx.NewSpaceContext(tc, otherSpace)
		filex := createRegularFileForTest(sc, sc.SpaceRootDir().ID, "other.pdf").Data
		sc.TTx.File.DeleteOneID(filex.ID).ExecX(sc)
	})
	f.inSpace(func(sc *ctxx.SpaceContext) {
		rootID := sc.SpaceRootDir().ID
		tagx := sc.TTx.Tag.Create().SetSpaceID(sc.Space.ID).SetName("Open").
			SetType(tagtype.Simple).SaveX(sc)
		propertyx := sc.TTx.Property.Create().SetSpaceID(sc.Space.ID).SetName("Total").
			SetType(fieldtype.Number).SaveX(sc)
		create := func(name string, parentID int64, isDeleted bool) string {
			filex := createRegularFileForTest(sc, parentID, name).Data
			if err := seedStoredFilesForBenchmarkRows(sc, []*enttenant.File{filex}); err != nil {
				t.Fatal(err)
			}
			sc.TTx.TagAssignment.Create().SetSpaceID(sc.Space.ID).SetFileID(filex.ID).
				SetTagID(tagx.ID).SaveX(sc)
			sc.TTx.FilePropertyAssignment.Create().SetSpaceID(sc.Space.ID).SetFileID(filex.ID).
				SetPropertyID(propertyx.ID).SetNumberValue(7).SaveX(sc)
			sc.TTx.DocumentNote.Create().SetSpaceID(sc.Space.ID).SetFileID(filex.ID).
				SetBody("Note").SaveX(sc)
			if isDeleted {
				sc.TTx.File.DeleteOneID(filex.ID).ExecX(sc)
			}
			return filex.PublicID.String()
		}
		outer := createDirectoryForTest(sc, rootID, "Outer")
		inner := createDirectoryForTest(sc, outer.ID, "Inner")
		f.trashedFileID = create("trashed.pdf", rootID, true)
		f.otherTrashedFileID = create("nested.pdf", inner.ID, true)
		f.keptFileID = create("kept.pdf", rootID, false)
		sc.TTx.File.DeleteOneID(inner.ID).ExecX(sc)
		sc.TTx.File.DeleteOneID(outer.ID).ExecX(sc)
	})
	return f
}

func (qq *permanentDeletionFixture) inTenant(fn func(tc *ctxx.TenantContext)) {
	qq.t.Helper()
	tenantx := qq.h.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), qq.tenant.ID)
	if err := withTenantContext(qq.t, qq.h, qq.account, tenantx, qq.db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		fn(tc)
		return nil
	}); err != nil {
		qq.t.Fatal(err)
	}
}

func (qq *permanentDeletionFixture) inSpace(fn func(sc *ctxx.SpaceContext)) {
	qq.t.Helper()
	qq.inTenant(func(tc *ctxx.TenantContext) {
		fn(ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().
			Where(space.Name("MCP permanent-deletion")).OnlyX(tc)))
	})
}

func (qq *permanentDeletionFixture) trashURL() string {
	return route.TrashRoot(qq.tenant.PublicID.String(), qq.spaceID)
}

func (qq *permanentDeletionFixture) remainingNames() []string {
	qq.t.Helper()
	var names []string
	qq.inSpace(func(sc *ctxx.SpaceContext) {
		names = sc.Space.QueryFiles().
			Where(file.IsRootDir(false), file.IsInInbox(false)).
			Order(file.ByName()).
			Select(file.FieldName).
			StringsX(schema.SkipSoftDelete(sc))
	})
	return names
}

func (qq *permanentDeletionFixture) assertRemaining(want ...string) {
	qq.t.Helper()
	if got := qq.remainingNames(); strings.Join(got, ", ") != strings.Join(want, ", ") {
		qq.t.Errorf("remaining files and folders = %v, want %v", got, want)
	}
}

func TestDeletePermanentlyRemovesFileWithEverythingThatBelongsToIt(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	endpoint := f.h.actions.Trash.DeletePermanentlyCmd.Endpoint()

	response := f.browserAt(f.trashURL(), endpoint, url.Values{"FileID": {f.trashedFileID}})
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}
	assertContains(t, response.Body.String(), "«trashed.pdf» deleted permanently.")
	f.assertRemaining("Inner", "Outer", "kept.pdf", "nested.pdf")
	f.inSpace(func(sc *ctxx.SpaceContext) {
		// one for each of the two remaining files
		for name, count := range map[string]int{
			"tags":         sc.TTx.TagAssignment.Query().CountX(sc),
			"field values": sc.TTx.FilePropertyAssignment.Query().CountX(sc),
			"notes":        sc.TTx.DocumentNote.Query().CountX(sc),
			"versions": sc.TTx.FileVersion.Query().
				Where(fileversion.HasFileWith(file.IsInInbox(false))).CountX(sc),
		} {
			if count != 2 {
				t.Errorf("%d %s remain, want 2", count, name)
			}
		}
	})

	t.Run("file that is not in the Trash", func(t *testing.T) {
		response := f.browserAt(f.trashURL(), endpoint, url.Values{"FileID": {f.keptFileID}})
		if response.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", response.Code)
		}
		f.assertRemaining("Inner", "Outer", "kept.pdf", "nested.pdf")
	})
	t.Run("file of another Space", func(t *testing.T) {
		response := f.browserAt(
			route.TrashRoot(f.tenant.PublicID.String(), f.otherSpaceID),
			endpoint,
			url.Values{"FileID": {f.otherTrashedFileID}},
		)
		if response.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", response.Code)
		}
		f.assertRemaining("Inner", "Outer", "kept.pdf", "nested.pdf")
	})
}

func TestEmptyTrashDeletesOnlyTheTrashOfTheSpace(t *testing.T) {
	f := newPermanentDeletionFixture(t)

	page := f.get(f.trashURL())
	assertContains(t, page, "Empty Trash")
	assertContains(t, page, "Delete all files in the Trash of this Space (2) permanently?")

	response := f.browserAt(f.trashURL(), f.h.actions.Trash.EmptyTrashCmd.Endpoint(), nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}
	f.assertRemaining("kept.pdf")
	f.inTenant(func(tc *ctxx.TenantContext) {
		sc := ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().Where(space.Name("Other")).OnlyX(tc))
		if !sc.Space.QueryFiles().Where(file.Name("other.pdf")).ExistX(schema.SkipSoftDelete(sc)) {
			t.Error("the Trash of another Space was emptied")
		}
	})
	if strings.Contains(f.get(f.trashURL()), "Empty Trash") {
		t.Error("an empty Trash offers to empty it")
	}
}

func TestOrganizationCanDisablePermanentDeletion(t *testing.T) {
	f := newPermanentDeletionFixture(t)
	settingsURL := route.OrganizationSettings(f.tenant.PublicID.String())
	setAllowed := func(value string) int {
		t.Helper()
		return f.browserAt(settingsURL, f.h.actions.Dashboard.SetPermanentDeletionCmd.Endpoint(),
			url.Values{"IsAllowed": {value}}).Code
	}
	assertContains(t, f.get(settingsURL), "Disable permanent deletion")
	if code := setAllowed("false"); code != http.StatusOK {
		t.Fatalf("disable: status = %d", code)
	}
	assertContains(t, f.get(settingsURL), "Enable permanent deletion")

	before := f.remainingNames()
	for endpoint, data := range map[string]url.Values{
		f.h.actions.Trash.DeletePermanentlyCmd.Endpoint(): {"FileID": {f.trashedFileID}},
		f.h.actions.Trash.EmptyTrashCmd.Endpoint():        nil,
	} {
		if response := f.browserAt(f.trashURL(), endpoint, data); response.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", endpoint, response.Code)
		}
	}
	f.assertRemaining(before...)
	page := f.get(route.TrashFile(f.tenant.PublicID.String(), f.spaceID, f.trashedFileID))
	assertContains(t, page, "Restore")
	for _, label := range []string{"Delete permanently", "Empty Trash"} {
		if strings.Contains(page, label) {
			t.Errorf("Trash offers %q although the organization does not allow it", label)
		}
	}

	t.Run("only owners can change the option", func(t *testing.T) {
		f.inTenant(func(tc *ctxx.TenantContext) {
			tc.User.Update().SetRole(tenantrole.User).ExecX(tc)
		})
		if code := setAllowed("true"); code != http.StatusForbidden {
			t.Errorf("status = %d, want 403", code)
		}
	})
}
