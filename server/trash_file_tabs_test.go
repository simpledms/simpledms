package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/ui/uix/route"
)

func TestTrashShowsFieldsAndVersionsOfDeletedFileReadOnly(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "trash-tabs")
	if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		sc := ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().
			Where(space.Name("MCP trash-tabs")).OnlyX(tc))
		filex := sc.TTx.File.Query().
			Where(file.PublicID(entx.NewCIText(fixture.fileID))).OnlyX(sc)
		propertyx := sc.TTx.Property.Create().SetSpaceID(sc.Space.ID).
			SetName("Total").SetType(fieldtype.Money).SetUnit("CHF").SaveX(sc)
		sc.TTx.FilePropertyAssignment.Create().SetSpaceID(sc.Space.ID).
			SetFileID(filex.ID).SetPropertyID(propertyx.ID).SetNumberValue(1250).SaveX(sc)
		filex.Update().SetDeletedAt(time.Now()).SetDeletedBy(sc.User.ID).SaveX(sc)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	for tab, want := range map[string][]string{
		"fields":   {"Total (CHF)", "12.50"},
		"versions": {"Version 1"},
	} {
		t.Run(tab, func(t *testing.T) {
			rr := fixture.browserAt(
				route.TrashFile(fixture.tenant.PublicID.String(), fixture.spaceID, fixture.fileID),
				h.actions.Trash.FileTabsPartial.Endpoint(),
				url.Values{"FileID": {fixture.fileID}, "ActiveTab": {tab}},
			)
			body := rr.Body.String()
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rr.Code, body)
			}
			for _, text := range want {
				if !strings.Contains(body, text) {
					t.Errorf("tab does not show %q", text)
				}
			}
			for _, action := range []string{
				h.actions.Browse.AddFilePropertyCmd.FormEndpoint(),
				h.actions.Browse.SetFilePropertyCmd.Endpoint(),
				h.actions.Browse.RemoveFilePropertyCmd.Endpoint(),
				h.actions.Browse.FileVersionUploadDialogPartial.Endpoint(),
				h.actions.Browse.FileVersionFromInboxDialog.Endpoint(),
			} {
				if strings.Contains(body, action) {
					t.Errorf("tab offers %s for a deleted file", action)
				}
			}
		})
	}
}
