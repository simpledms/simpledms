package mcp

type FileDeletionData struct {
	FileID  string `json:"file_id"`
	Name    string `json:"name"`
	Deleted bool   `json:"deleted"`
}
