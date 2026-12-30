package ui_test

import (
	"html/template"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	coreui "github.com/simpledms/simpledms/core/ui"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/i18n"
	"github.com/simpledms/simpledms/ui"
	"github.com/simpledms/simpledms/util/httpx"
)

// The titles and buttons of forms are created once, when the server starts, and are shared by all
// requests.
func TestSharedTextsKeepTheLanguageOfEachRequest(t *testing.T) {
	templates := template.New("app")
	templates.Funcs(ui.TemplateFuncMap(templates, ui.NewAssetVersions(fstest.MapFS{})))
	if _, err := templates.ParseFS(coreui.WidgetFS, "widget/*.gohtml"); err != nil {
		t.Fatal(err)
	}
	renderer := ui.NewRenderer(templates)
	i18nx := i18n.NewI18n()
	label := widget.T("Save")

	var requests sync.WaitGroup
	for language, want := range map[string]string{"en": "Save", "de": "Speichern"} {
		requests.Go(func() {
			ctx := ctxx.NewVisitorContext(t.Context(), nil, i18nx, language, "", false, false, false)
			for range 2_000 {
				rr := httptest.NewRecorder()
				err := renderer.Render(
					httpx.NewResponseWriter(rr), ctx, &widget.Button{Label: label},
				)
				if err != nil {
					t.Error(err)
					return
				}
				if !strings.Contains(rr.Body.String(), want) {
					t.Errorf("button for %q is not labelled %q: %s", language, want, rr.Body.String())
					return
				}
			}
		})
	}
	requests.Wait()
}
