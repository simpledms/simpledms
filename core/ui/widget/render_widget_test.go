package widget

import (
	"bytes"
	"html/template"
	"testing"
)

// renderWidgetHTML renders one widget; its child widgets render as nothing.
func renderWidgetHTML(t *testing.T, templateName string, data any, filenames ...string) string {
	t.Helper()
	tmpl, err := template.New("widgets").Funcs(template.FuncMap{
		"render": func(_ any, _ any) string { return "" },
		"tr":     func(_ any, text string) string { return text },
	}).ParseFiles(append(filenames, "htmx_attrs.gohtml")...)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := tmpl.ExecuteTemplate(&output, templateName, data); err != nil {
		t.Fatal(err)
	}
	return output.String()
}
