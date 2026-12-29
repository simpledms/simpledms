package mcp

type InboxTransferDestinationsData struct {
	Destinations []InboxTransferDestinationData `json:"destinations"`
	HasMore      bool                           `json:"has_more"`
	NextOffset   *int                           `json:"next_offset,omitempty"`
}
