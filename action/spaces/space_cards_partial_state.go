package spaces

// SpaceCardsPartialState filters the Spaces by name. The search field keeps the query in the
// page URL, so a refresh after a Space change keeps the filter.
type SpaceCardsPartialState struct {
	SearchQuery string `url:"q,omitempty"`
}
