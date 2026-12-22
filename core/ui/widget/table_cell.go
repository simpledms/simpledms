package widget

type TableCell struct {
	Child   IWidget
	ColSpan int

	// Leading renders before the child, such as an icon that tells files from folders.
	Leading IWidget
	// IsEndAligned aligns numbers at the end of the column.
	IsEndAligned bool

	// NarrowSupportingText and NarrowTrailingText summarize the other columns in the name cell
	// while a narrow table hides them: below the name and at the end of the row.
	NarrowSupportingText IWidget
	NarrowTrailingText   IWidget
}
