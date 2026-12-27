package file

import (
	"time"
)

type DuplicateMatch struct {
	TenantPublicID    string
	SpacePublicID     string
	SpaceName         string
	ParentDirPublicID string
	ParentDirName     string
	ParentDirIsRoot   bool
	FilePublicID      string
	FileName          string
	IsInInbox         bool
	VersionNumber     int
	IsCurrentVersion  bool
	UploadedAt        time.Time
	Size              int64
	ContentSHA256     string
}
