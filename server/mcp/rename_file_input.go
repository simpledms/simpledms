package mcp

type RenameFileInput struct {
	FileID      string `json:"file_id"`
	NewFilename string `json:"new_filename" jsonschema:"Up to 255 bytes, with file extension and without path"`
}
