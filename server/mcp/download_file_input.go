package mcp

type DownloadFileInput struct {
	FileID        string `json:"file_id" jsonschema:"Public file identifier"`
	VersionNumber *int   `json:"version_number,omitempty" jsonschema:"Omit for the current version"`
	Offset        int64  `json:"offset,omitempty" jsonschema:"First byte to read, default 0"`
	Length        *int   `json:"length,omitempty" jsonschema:"Maximum bytes, default and maximum 1048576 (1 MiB)"`
}
