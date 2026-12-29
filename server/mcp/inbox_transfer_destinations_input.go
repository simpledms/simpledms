package mcp

type InboxTransferDestinationsInput struct {
	FileID string `json:"file_id" jsonschema:"Public identifier of a file in the Inbox"`
	Offset int    `json:"offset,omitempty" jsonschema:"Result offset"`
	Limit  *int   `json:"limit,omitempty" jsonschema:"Maximum results, default 50 and maximum 100"`
}
