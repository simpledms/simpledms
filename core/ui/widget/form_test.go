package widget

import (
	"regexp"
	"strings"
	"testing"
)

// A form with a link role is announced as one link that contains all its fields.
func TestFormIsNotAnnouncedAsLink(t *testing.T) {
	html := renderWidgetHTML(t, "Form", &Form{HTMXAttrs: HTMXAttrs{HxPost: "/-/save"}}, "form.gohtml")
	tag := regexp.MustCompile(`<form[^>]*>`).FindString(html)
	if !strings.Contains(tag, `hx-trigger="submit"`) || strings.Contains(tag, "role=") {
		t.Errorf("form tag = %s, want a submit trigger and no role", tag)
	}
}
