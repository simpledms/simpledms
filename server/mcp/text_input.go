package mcp

type TextInput struct {
	FileID string `json:"file_id" jsonschema:"Public file identifier"`
	Offset int    `json:"offset,omitempty" jsonschema:"First character to read, default 0"`
	Length *int   `json:"length,omitempty" jsonschema:"Maximum characters, default 12000 and maximum 50000"`
}
