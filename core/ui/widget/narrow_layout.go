package widget

type NarrowLayout struct {
	Widget[NarrowLayout]

	// TODO just a workaround, layout should not know about AppBar
	AppBar *AppBar

	Navigation *NavigationRail
	Content    IWidget

	WithPoweredBy bool
}

// NavigationRailWidget returns the rail, or nil, for responses that render only the rail.
func (qq *NarrowLayout) NavigationRailWidget() *NavigationRail {
	return qq.Navigation
}
