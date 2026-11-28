package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/space"
	"github.com/simpledms/simpledms/util/httpx"
)

func TestOCRContentDialogShowsSearchContentOrXbergMarkdown(t *testing.T) {
	harness := newActionTestHarness(t)

	accountx, tenantx := signUpAccount(t, harness, "ocr-content-dialog@example.com")
	tenantDB := initTenantDB(t, harness, tenantx)
	tenantx = harness.mainDB.ReadWriteConn.Tenant.GetX(context.Background(), tenantx.ID)

	err := withTenantContext(t, harness, accountx, tenantx, tenantDB, func(
		_ *entmain.Tx,
		_ *enttenant.Tx,
		tenantCtx *ctxx.TenantContext,
	) error {
		createSpaceViaCmd(t, harness.actions, tenantCtx, "OCR Content Dialog")
		spacex := tenantCtx.TTx.Space.Query().Where(space.Name("OCR Content Dialog")).OnlyX(tenantCtx)
		spaceCtx := ctxx.NewSpaceContext(tenantCtx, spacex)

		filex := createRegularFileForTest(spaceCtx, spaceCtx.SpaceRootDir().ID, "invoice.pdf")
		now := time.Now()
		spaceCtx.TTx.File.UpdateOneID(filex.Data.ID).
			SetOcrContent("tika-search-text").
			SetOcrSuccessAt(now).
			SetOcrMarkdown("| xberg-markdown-table |").
			SetOcrMarkdownSuccessAt(now).
			ExecX(spaceCtx)

		renderDialog := func(isMarkdown bool) (string, error) {
			form := url.Values{}
			form.Set("FileID", filex.Data.PublicID.String())
			form.Set("IsMarkdown", strconv.FormatBool(isMarkdown))
			req := httptest.NewRequest(
				http.MethodPost,
				harness.actions.Browse.OCRContentDialog.Endpoint(),
				strings.NewReader(form.Encode()),
			)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")

			rr := httptest.NewRecorder()
			err := harness.actions.Browse.OCRContentDialog.Handler(
				httpx.NewResponseWriter(rr),
				httpx.NewRequest(req),
				spaceCtx,
			)
			if err != nil {
				return "", err
			}
			if rr.Code != http.StatusOK {
				return "", fmt.Errorf("expected status %d, got %d", http.StatusOK, rr.Code)
			}
			return rr.Body.String(), nil
		}

		ocrBody, err := renderDialog(false)
		if err != nil {
			return fmt.Errorf("render OCR dialog: %w", err)
		}
		if !strings.Contains(ocrBody, "tika-search-text") || strings.Contains(ocrBody, "xberg-markdown-table") {
			return fmt.Errorf("expected OCR dialog to show only the search content")
		}

		markdownBody, err := renderDialog(true)
		if err != nil {
			return fmt.Errorf("render markdown dialog: %w", err)
		}
		if !strings.Contains(markdownBody, "xberg-markdown-table") ||
			strings.Contains(markdownBody, "tika-search-text") {
			return fmt.Errorf("expected markdown dialog to show only the Xberg markdown")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("OCR content dialog: %v", err)
	}
}
