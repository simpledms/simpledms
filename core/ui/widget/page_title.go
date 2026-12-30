package widget

// PageTitle sets the title of the browser tab when HTMX loads a page.
type PageTitle struct {
	Widget[PageTitle]

	Title *Text
}
