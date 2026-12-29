package mcp

type CreateAndAssignTagInput struct {
	Name    string `json:"name" jsonschema:"Up to 300 characters"`
	Type    string `json:"type" jsonschema:"Simple or Super (composed Tag)"`
	GroupID string `json:"group_id,omitempty"`
	FileID  string `json:"file_id"`
}
