package widget

import (
	"html/template"
	"strings"
)

// tableNameMinWidth keeps the column that names the rows readable beside the fixed-width ones.
const tableNameMinWidth = "14rem"

// Table shows rows that are as tall as list items, with lines between them. It fits its columns
// into the available width and scrolls horizontally in the surrounding scroll area once the name
// column would get too narrow. In a narrow list, such as beside a detail, it shows only the name
// column with a summary of the others, see TableCell.
type Table struct {
	Widget[Table]
	HTMXAttrs

	Columns []*TableColumn
	Rows    []*TableRow
}

// NamesRows reports whether the first column names the rows, so that the table can do without
// the others in a narrow list.
func (qq *Table) NamesRows() bool {
	return len(qq.Columns) > 0 && qq.Columns[0].NamesRows
}

// GetMinWidth returns the least width of the table while it shows all its columns.
func (qq *Table) GetMinWidth() template.CSS {
	widths := make([]string, 0, len(qq.Columns))
	for _, column := range qq.Columns {
		if column.Width == "" {
			widths = append(widths, tableNameMinWidth)
			continue
		}
		widths = append(widths, column.Width)
	}
	if len(widths) == 0 {
		return "0px"
	}
	return template.CSS("calc(" + strings.Join(widths, " + ") + ")")
}
