package mcp

type UploadFileInput struct {
	Filename      string `json:"filename" jsonschema:"Up to 255 characters, with file extension and without path"`
	ContentBase64 string `json:"content_base64" jsonschema:"Base64 content without line breaks, at most 10 MiB decoded or less if the organization has a lower upload limit"`
}
