package server

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/hook"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/model/main/common/filesource"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

// Without an error the user would see nothing at all, neither files nor a message.
func TestUnzipArchiveReportsFailureToAddFiles(t *testing.T) {
	h := newActionTestHarnessWithS3AndEncryption(t, true)
	owner, tenantx := signUpAccount(t, h, "unzip-failure@example.com")
	db := initTenantDB(t, h, tenantx)
	tenantx = h.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), tenantx.ID)
	db.ReadWriteConn.File.Use(func(next enttenant.Mutator) enttenant.Mutator {
		return hook.FileFunc(func(
			ctx context.Context, m *enttenant.FileMutation,
		) (enttenant.Value, error) {
			if source, _ := m.Source(); source == filesource.SystemExtraction {
				return nil, errors.New("disk full")
			}
			return next.Mutate(ctx, m)
		})
	})

	if err := withTenantContext(t, h, owner, tenantx, db, func(
		_ *entmain.Tx, _ *enttenant.Tx, tc *ctxx.TenantContext,
	) error {
		createSpaceViaCmd(t, h.actions, tc, "Archives")
		spaceCtx := ctxx.NewSpaceContext(tc, tc.TTx.Space.Query().Where(space.Name("Archives")).OnlyX(tc))
		zipData := createZipArchive(t)
		fs := h.infra.FileSystem()
		prepared, err := fs.PrepareFileUploadWithSource(
			spaceCtx, "archive.zip", spaceCtx.SpaceRootDir().ID, false, filesource.WebInterface,
		)
		if err != nil {
			return err
		}
		uploaded, err := fs.UploadPreparedFileWithExpectedSize(
			spaceCtx, bytes.NewReader(zipData), prepared, int64(len(zipData)),
		)
		if err != nil {
			return err
		}
		if err = fs.FinalizePreparedUploadWithoutMime(spaceCtx, prepared, uploaded); err != nil {
			return err
		}

		form := url.Values{"FileID": {prepared.FilePublicID}}
		req := httptest.NewRequest(
			http.MethodPost, h.actions.Browse.UnzipArchiveCmd.Endpoint(), strings.NewReader(form.Encode()),
		)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		err = h.actions.Browse.UnzipArchiveCmd.Handler(
			httpx.NewResponseWriter(httptest.NewRecorder()), httpx.NewRequest(req), spaceCtx,
		)
		httpErr, ok := errors.AsType[*e.HTTPError](err)
		if !ok || httpErr.Message() != "The archive could not be unzipped. No files were added." {
			t.Errorf("error = %v, want a message for the user", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
