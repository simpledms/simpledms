package mcp

type RenameDocumentTypeInput struct {
	DocumentTypeID string `json:"document_type_id"`
	Name           string `json:"name" jsonschema:"Up to 300 characters"`
}
