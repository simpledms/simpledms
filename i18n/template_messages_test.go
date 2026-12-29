package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"golang.org/x/text/language"
)

// gotext merges the texts that are assigned to the same variable, and translates all of them like
// the last one.
func TestImportTitlesHaveTheirOwnTranslation(t *testing.T) {
	printer := NewI18n().Printer(language.German)
	for text, want := range map[string]string{
		"Import file":          "Datei importieren",
		"Import file from URL": "Datei von URL importieren",
	} {
		if got := printer.Sprintf(text); got != want {
			t.Errorf("%q is translated as %q, want %q", text, got, want)
		}
	}
}

// gotext does not read templates, so their texts are easily forgotten in template_messages.go and
// then stay in English in every language.
func TestTextsOfTemplatesAreInTheCatalog(t *testing.T) {
	templates, err := filepath.Glob("../core/ui/widget/*.gohtml")
	if err != nil {
		t.Fatal(err)
	}
	translation := regexp.MustCompile(`\btr \S+ "([^"]+)"`)
	count := 0
	for _, path := range templates {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range translation.FindAllStringSubmatch(string(content), -1) {
			count++
			if _, ok := messageKeyToIndex[match[1]]; !ok {
				t.Errorf("%s: %q is missing in the catalog", filepath.Base(path), match[1])
			}
		}
	}
	if count == 0 {
		t.Fatal("found no texts in the templates")
	}
}
