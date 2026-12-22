package widget

import "html/template"

type TableColumn struct {
	Label IWidget

	// Width fixes the width of the column, such as "9rem". Columns without one share the rest.
	Width string
	// IsEndAligned aligns the label like the cells of a numeric column, see TableCell.
	IsEndAligned bool
	// NamesRows marks the first column as the one that a narrow table keeps.
	NamesRows bool
}

// GetStyle fixes the width of the column.
func (qq *TableColumn) GetStyle() template.CSS {
	if qq.Width == "" {
		return ""
	}
	return template.CSS("width: " + qq.Width)
}
