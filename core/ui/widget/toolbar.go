package widget

// Toolbar contains actions related to the current page.
type Toolbar struct {
	Widget[Toolbar]

	label    string
	children []IWidget // TODO or Content?
}

// NewToolbar creates a standard horizontal docked toolbar.
func NewToolbar(label string, children ...IWidget) *Toolbar {
	return &Toolbar{
		label:    label,
		children: children,
	}
}

// Label returns the toolbar's accessible label.
func (qq *Toolbar) Label() string {
	return qq.label
}

// Children returns the toolbar actions.
func (qq *Toolbar) Children() []IWidget {
	return qq.children
}
