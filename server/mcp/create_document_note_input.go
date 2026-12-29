package mcp

type CreateDocumentNoteInput struct {
	FileID string `json:"file_id"`
	Title  string `json:"title" jsonschema:"Up to 300 characters"`
	Body   string `json:"body" jsonschema:"Up to 50000 characters"`
}
