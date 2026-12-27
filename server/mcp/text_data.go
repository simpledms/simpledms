package mcp

const (
	TextFormatMarkdown = "markdown"
	TextFormatText     = "text"
)

type TextData struct {
	FileID        string `json:"file_id"`
	VersionNumber int    `json:"version_number"`
	Available     bool   `json:"available"`
	// UnavailableReason is an ocrutil.Status, set unless Available.
	UnavailableReason string `json:"unavailable_reason,omitempty" jsonschema:"not_set_up, too_large, failed, or pending (try again later)"`
	// Format is TextFormatMarkdown or TextFormatText if Available.
	Format     string `json:"format,omitempty"`
	Text       string `json:"text"`
	HasMore    bool   `json:"has_more"`
	NextOffset *int   `json:"next_offset,omitempty"`
}
