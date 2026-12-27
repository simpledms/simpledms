package server

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/common/filesource"
	"github.com/simpledms/simpledms/model/main/common/storagetype"
	"github.com/simpledms/simpledms/util/httpx"
)

// The page names the shared files, and says so when they are gone instead of offering Spaces.
func TestSelectSpacePageNamesFilesUntilTheyExpire(t *testing.T) {
	harness := newActionTestHarness(t)
	accountx, tenantx := signUpAccount(t, harness, "select-space@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	err := withTenantContext(t, harness, accountx, tenantx, tenantDB, func(
		mainTx *entmain.Tx, _ *enttenant.Tx, tenantCtx *ctxx.TenantContext,
	) error {
		createSpaceViaCmd(t, harness.actions, tenantCtx, "Accounting")
		for filename, expiresAt := range map[string]time.Time{
			"invoice.pdf": time.Now().Add(time.Minute),
			"expired.pdf": time.Now().Add(-time.Minute),
		} {
			mainTx.TemporaryFile.Create().
				SetOwnerID(accountx.ID).
				SetFilename(filename).
				SetSource(filesource.PWAOSOpen).
				SetSizeInStorage(1).
				SetStorageType(storagetype.Local).
				SetStoragePath("test").
				SetStorageFilename(filename).
				SetUploadToken("token-" + strings.TrimSuffix(filename, ".pdf")).
				SetUploadSucceededAt(time.Now()).
				SetExpiresAt(expiresAt).
				SaveX(tenantCtx)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	page := func(token string) string {
		t.Helper()
		var body string
		err := withMainContext(t, harness, accountx, func(_ *entmain.Tx, mainCtx *ctxx.MainContext) error {
			req := httptest.NewRequest("GET", "/open-file/select-space/"+token, nil)
			req.SetPathValue("upload_token", token)
			rr := httptest.NewRecorder()
			err := harness.actions.OpenFile.SelectSpacePage.Handler(
				httpx.NewResponseWriter(rr), httpx.NewRequest(req), mainCtx,
			)
			body = rr.Body.String()
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return body
	}

	available := page("token-invoice")
	for _, want := range []string{"invoice.pdf", "Select a Space within 15 minutes.", "consume-uploads"} {
		if !strings.Contains(available, want) {
			t.Errorf("page of available files does not contain %q", want)
		}
	}
	expired := page("token-expired")
	if !strings.Contains(expired, "The files are no longer available.") ||
		strings.Contains(expired, "consume-uploads") {
		t.Error("page of expired files still offers Spaces")
	}
}
