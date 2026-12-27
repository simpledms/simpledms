package mcp

type DirectoryInput struct {
	DirectoryID string `json:"directory_id,omitempty"`
	Offset      int    `json:"offset,omitempty" jsonschema:"Result offset"`
	Limit       *int   `json:"limit,omitempty" jsonschema:"Maximum results, default 50 and maximum 100"`
}
