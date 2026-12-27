package mcp

type GetDocumentNoteInput struct {
	DocumentNoteInput
	Offset int  `json:"offset,omitempty" jsonschema:"First character of the body to read, default 0"`
	Length *int `json:"length,omitempty" jsonschema:"Maximum characters, default 12000 and maximum 50000"`
}
