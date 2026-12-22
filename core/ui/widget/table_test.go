package widget

import (
	"html/template"
	"testing"
)

func TestTableGetMinWidth(t *testing.T) {
	for name, test := range map[string]struct {
		columns []*TableColumn
		want    template.CSS
	}{
		"no columns": {nil, "0px"},
		"name keeps its least width beside fixed columns": {
			[]*TableColumn{{NamesRows: true}, {Width: "8rem"}, {Width: "6rem"}},
			"calc(14rem + 8rem + 6rem)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := (&Table{Columns: test.columns}).GetMinWidth(); got != test.want {
				t.Errorf("GetMinWidth() = %q, want %q", got, test.want)
			}
		})
	}
}

// A table without the name column must keep all its columns in a narrow list, because no cell
// summarizes them.
func TestTableNamesRows(t *testing.T) {
	for name, test := range map[string]struct {
		columns []*TableColumn
		want    bool
	}{
		"no columns":          {nil, false},
		"without name column": {[]*TableColumn{{Width: "8rem"}}, false},
		"with name column":    {[]*TableColumn{{NamesRows: true}, {Width: "8rem"}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := (&Table{Columns: test.columns}).NamesRows(); got != test.want {
				t.Errorf("NamesRows() = %t, want %t", got, test.want)
			}
		})
	}
}
