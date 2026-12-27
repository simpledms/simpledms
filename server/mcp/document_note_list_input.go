package mcp

type DocumentNoteListInput struct {
	FileID      string `json:"file_id"`
	ShowHistory bool   `json:"show_history,omitempty"`
	Offset      int    `json:"offset,omitempty" jsonschema:"Result offset"`
	Limit       *int   `json:"limit,omitempty" jsonschema:"Maximum results, default 50 and maximum 100"`
}
