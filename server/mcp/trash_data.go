package mcp

type TrashData struct {
	Files                    []TrashedFileData `json:"files"`
	PermanentDeletionAllowed bool              `json:"permanent_deletion_allowed"`
	HasMore                  bool              `json:"has_more"`
	NextOffset               *int              `json:"next_offset,omitempty"`
}
