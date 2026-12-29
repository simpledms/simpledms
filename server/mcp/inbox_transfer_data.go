package mcp

type InboxTransferData struct {
	FileID      string                       `json:"file_id"`
	Destination InboxTransferDestinationData `json:"destination"`
}
