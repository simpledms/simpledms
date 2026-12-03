package widget

import (
	"bytes"
	"html/template"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A chip bar sits in narrow containers such as the first-Space card. Its chips wrap onto
// further lines instead of scrolling sideways behind a hidden scrollbar, where chips past the
// edge are cut off without any hint that more exist.
func TestChipBarWrapsChipsInsteadOfHidingThemInAScrollArea(t *testing.T) {
	tmpl, err := template.New("chipBar").Funcs(template.FuncMap{
		"render": func(_ any, _ IWidget) string { return "" },
	}).ParseFiles("chip_bar.gohtml")
	if err != nil {
		t.Fatal(err)
	}
	chipBar := &ChipBar{Widget: Widget[ChipBar]{ID: "suggestions"}}
	var output bytes.Buffer
	if err := tmpl.ExecuteTemplate(&output, "ChipBar", chipBar); err != nil {
		t.Fatal(err)
	}

	match := regexp.MustCompile(`(?s)class="([^"]*)"`).FindStringSubmatch(output.String())
	if match == nil {
		t.Fatalf("chip bar has no class attribute:\n%s", output.String())
	}
	classes := strings.Fields(match[1])
	if !slices.Contains(classes, "flex-wrap") {
		t.Errorf("chip bar does not wrap its chips: %v", classes)
	}
	// Matches every overflow utility by prefix, because Tailwind scans this directory and
	// would generate CSS for a complete class name written here.
	for _, class := range classes {
		if strings.HasPrefix(class, "overflow-") || class == "hide-scrollbar" {
			t.Errorf("chip bar hides overflowing chips in a scroll area (%s): %v", class, classes)
		}
	}
}
