package widget

// ListStyle controls the visual treatment of a List.
type ListStyle int

const (
	// ListStyleStandard renders transparent expressive list items and is the default.
	ListStyleStandard ListStyle = iota
	// ListStyleSegmented renders filled expressive list items. Panes and dialogs give
	// surfaceBright a step from their own surface, so the segments are visible in both modes.
	ListStyleSegmented
)

type List struct {
	Widget[List]
	HTMXAttrs
	Children      IWidget
	HideOnDesktop bool
	Style         ListStyle
}

// IsStyleStandard reports whether the list uses the transparent expressive style.
func (qq *List) IsStyleStandard() bool {
	return qq.Style == ListStyleStandard
}
