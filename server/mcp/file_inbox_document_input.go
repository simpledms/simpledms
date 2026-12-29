package mcp

type FileInboxDocumentInput struct {
	FileID                 string `json:"file_id"`
	DestinationDirectoryID string `json:"destination_directory_id"`
	Filename               string `json:"filename,omitempty" jsonschema:"New name with up to 255 bytes; omit to keep the current one"`
	NewDirectoryName       string `json:"new_directory_name,omitempty" jsonschema:"Directory to create in the destination for the file, up to 255 bytes"`
}
