package mcp

import (
	"time"
)

type TrashedFileData struct {
	FileID    string         `json:"file_id"`
	Name      string         `json:"name"`
	DeletedAt time.Time      `json:"deleted_at"`
	DeletedBy *NoteActorData `json:"deleted_by,omitempty"`
}
