package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/ui/uix/route"
)

// A Space cannot be opened without its root folder, and folders cannot be restored. The root folder
// has the name of its Space and is renamed with it.
func TestRootFolderCannotBeDeletedOrRenamed(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixture(t, h, "root-folder")
	tenantID := fixture.tenant.PublicID.String()

	const spaceName = "Empty Space"
	var spaceID, rootID string
	inTenant := func(fn func(tenantCtx *ctxx.TenantContext)) {
		t.Helper()
		if err := withTenantContext(t, h, fixture.account, fixture.tenant, fixture.db, func(
			_ *entmain.Tx, _ *enttenant.Tx, tenantCtx *ctxx.TenantContext,
		) error {
			fn(tenantCtx)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	inTenant(func(tenantCtx *ctxx.TenantContext) {
		createSpaceViaCmd(t, h.actions, tenantCtx, spaceName)
		spacex := tenantCtx.TTx.Space.Query().Where(space.Name(spaceName)).OnlyX(tenantCtx)
		spaceID = spacex.PublicID.String()
		rootID = ctxx.NewSpaceContext(tenantCtx, spacex).SpaceRootDir().PublicID.String()
	})

	for _, tc := range []struct {
		name        string
		endpoint    string
		form        url.Values
		wantMessage string
	}{
		{
			name:        "rename",
			endpoint:    h.actions.Browse.RenameFileCmd.Endpoint(),
			form:        url.Values{"FileID": {rootID}, "NewFilename": {"Renamed"}},
			wantMessage: "The root folder cannot be renamed.",
		},
		{
			name:        "delete",
			endpoint:    h.actions.Browse.DeleteFileCmd.Endpoint(),
			form:        url.Values{"FileID": {rootID}},
			wantMessage: "The root folder cannot be deleted.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			browseURL := route.Browse(tenantID, spaceID, rootID)
			response := fixture.browserAt(browseURL, tc.endpoint, tc.form)
			if response.Code != http.StatusBadRequest ||
				!strings.Contains(response.Body.String(), tc.wantMessage) {
				t.Errorf("status = %d, want %d with %q",
					response.Code, http.StatusBadRequest, tc.wantMessage)
			}

			response = fixture.browserAt(
				browseURL,
				h.actions.Browse.ListDirPartial.Endpoint(),
				url.Values{"CurrentDirID": {rootID}},
			)
			if response.Code != http.StatusOK {
				t.Fatalf("open Space afterwards: status = %d, want %d", response.Code, http.StatusOK)
			}
			inTenant(func(tenantCtx *ctxx.TenantContext) {
				spacex := tenantCtx.TTx.Space.Query().
					Where(space.PublicID(entx.NewCIText(spaceID))).OnlyX(tenantCtx)
				rootDir := ctxx.NewSpaceContext(tenantCtx, spacex).SpaceRootDir()
				if rootDir.Name != spaceName {
					t.Errorf("root folder name = %q, want %q", rootDir.Name, spaceName)
				}
			})
		})
	}
}
