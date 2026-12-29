package mcp

type SearchFilesInput struct {
	Query           string                `json:"query,omitempty" jsonschema:"Up to 300 characters"`
	Sort            string                `json:"sort,omitempty" jsonschema:"newestFirst, oldestFirst, name, or rank"`
	TagIDs          []string              `json:"tag_ids,omitempty" jsonschema:"Up to 32 public Tag identifiers"`
	DocumentTypeID  string                `json:"document_type_id,omitempty"`
	PropertyFilters []PropertyFilterInput `json:"property_filters,omitempty" jsonschema:"Up to 32 filters"`
	FileTypes       []string              `json:"file_types,omitempty" jsonschema:"Up to 32 filename extensions with a dot, such as .pdf, or none for files without an extension"`
	Offset          int                   `json:"offset,omitempty" jsonschema:"Result offset"`
	Limit           *int                  `json:"limit,omitempty" jsonschema:"Maximum results, default 50 and maximum 100"`
}
