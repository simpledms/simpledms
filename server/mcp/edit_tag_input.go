package mcp

type EditTagInput struct {
	TagID string `json:"tag_id"`
	Name  string `json:"name" jsonschema:"Up to 300 characters"`
}
