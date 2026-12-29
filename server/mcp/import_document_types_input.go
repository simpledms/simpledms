package mcp

type ImportDocumentTypesInput struct {
	TemplateKeys []string `json:"template_keys" jsonschema:"1 to 64 keys from list_document_type_templates"`
}
