package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/model/main/common/language"
	documenttypemodel "github.com/simpledms/simpledms/model/tenant/documenttype"
	"github.com/simpledms/simpledms/model/tenant/library"
	"github.com/simpledms/simpledms/util/cookiex"
	"github.com/simpledms/simpledms/util/httpx"
)

// HTTP errors are created from their English source text: JSON clients receive English in
// `message`. The router translates the snackbar and `localizedMessage` into the visitor's language.

func TestFormValidationErrorIsCreatedFromEnglishSourceText(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "form-validation-source-text")
	setAccountLanguage(t, h, fixture, language.German)
	handler := func(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
		_, err := autil.FormData[struct {
			Name string `validate:"required"`
		}](rw, req, ctx)
		return err
	}

	response := serveHTTPErrorRequest(h.router.wrapTx(handler, true), fixture.session, "")
	assertErrorSnackbar(t, response, http.StatusBadRequest, "«Name» ist erforderlich.")

	response = serveHTTPErrorRequest(
		h.router.wrapTx(handler, true), fixture.session, "application/json",
	)
	assertJSONErrorMessage(t, response, http.StatusBadRequest, "«Name» is required.")
	if body := response.Body.String(); !strings.Contains(
		body, `"localizedMessage":"«Name» ist erforderlich."`,
	) {
		t.Fatalf("JSON error lacks the translation: %s", body)
	}
}

func TestLibraryImportIntoSpaceWithMetadataErrorIsCreatedFromEnglishSourceText(t *testing.T) {
	h := newActionTestHarness(t)
	fixture := newMCPFixtureWithWrites(t, h, "library-import-source-text")
	setAccountLanguage(t, h, fixture, language.German)
	templateKeys := []string{library.BuiltinTemplates()[0].Key}
	handler := func(_ httpx.ResponseWriter, _ *httpx.Request, ctx ctxx.Context) error {
		service := library.NewService()
		if err := service.ImportBuiltinDocumentTypes(ctx, templateKeys); err != nil {
			t.Fatalf("import into empty Space: %v", err)
		}
		return documenttypemodel.ImportFromLibrary(ctx, templateKeys)
	}
	serveInSpace := func(accept string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/-/http-error-source-text-test", nil)
		req.SetPathValue("tenant_id", fixture.tenant.PublicID.String())
		req.SetPathValue("space_id", fixture.spaceID)
		req.Header.Set("HX-Request", "true")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		req.AddCookie(&http.Cookie{Name: cookiex.SessionCookieName(), Value: fixture.session})
		rr := httptest.NewRecorder()
		h.router.wrapTx(handler, false)(rr, req)
		return rr
	}

	assertErrorSnackbar(
		t,
		serveInSpace(""),
		http.StatusBadRequest,
		"Der Import ist nur für Spaces ohne Dokumenttypen, Tags und Felder verfügbar.",
	)
	assertJSONErrorMessage(
		t,
		serveInSpace("application/json"),
		http.StatusBadRequest,
		"Import is only available for Spaces without document types, tags, and fields.",
	)
}
