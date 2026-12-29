package mcp

type EditDocumentNoteInput struct {
	DocumentNoteInput
	Title string `json:"title" jsonschema:"Up to 300 characters"`
	Body  string `json:"body" jsonschema:"Up to 50000 characters"`
}
