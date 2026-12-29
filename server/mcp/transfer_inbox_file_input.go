package mcp

type TransferInboxFileInput struct {
	FileID             string `json:"file_id" jsonschema:"Public identifier of a file in the Inbox"`
	DestinationSpaceID string `json:"destination_space_id" jsonschema:"Identifier from list_inbox_transfer_destinations"`
	Message            string `json:"message,omitempty" jsonschema:"Saved as a note of the file, up to 50000 characters"`
}
