package mcp

type InboxInput struct {
	Query   string   `json:"query,omitempty" jsonschema:"Up to 300 characters"`
	Sort    string   `json:"sort,omitempty" jsonschema:"newestFirst, oldestFirst, name, or rank"`
	Sources []string `json:"sources,omitempty" jsonschema:"UnknownLegacy, WebInterface, PWAOSOpen, URLImport, WebDAV, SystemExtraction, or MCP"`
	Offset  int      `json:"offset,omitempty" jsonschema:"Result offset"`
	Limit   *int     `json:"limit,omitempty" jsonschema:"Maximum results, default 50 and maximum 100"`
}
