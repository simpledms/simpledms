package collatex

import (
	"slices"
	"testing"
)

func TestCompareOrdersNamesAsReadersExpect(t *testing.T) {
	names := []string{"Zurich", "archive", "Year 10", "Ämter", "Year 2", "Bern"}
	slices.SortFunc(names, NewCompare("de-CH"))

	want := []string{"Ämter", "archive", "Bern", "Year 2", "Year 10", "Zurich"}
	if !slices.Equal(names, want) {
		t.Fatalf("got %q, want %q", names, want)
	}
}
