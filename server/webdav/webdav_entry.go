package webdav

import (
	"os"
	"strconv"

	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/util/mimetypex"
)

// webDAVEntry is a readable DMS file or folder resolved for one request.
type webDAVEntry struct {
	info webDAVFileInfo
	// fileID is the DMS file or folder; it is the Space root folder for the Files folder.
	fileID int64
	// stored is the current version of a file and nil for folders.
	stored *enttenant.StoredFile
}

// newWebDAVEntry expects filex loaded with its versions and their stored files.
func newWebDAVEntry(name string, filex *enttenant.File) (*webDAVEntry, error) {
	modTime := filex.UpdatedAt
	if filex.ModifiedAt != nil {
		modTime = *filex.ModifiedAt
	}
	if filex.IsDirectory {
		return &webDAVEntry{
			info: webDAVFileInfo{
				name:    name,
				isDir:   true,
				modTime: modTime,
			},
			fileID: filex.ID,
		}, nil
	}

	var current *enttenant.FileVersion
	for _, version := range filex.Edges.FileVersions {
		if current == nil || version.VersionNumber > current.VersionNumber {
			current = version
		}
	}
	if current == nil || current.Edges.StoredFile == nil {
		return nil, os.ErrNotExist
	}
	stored := current.Edges.StoredFile
	// A new version need not touch the File row, so the version time keeps Last-Modified and
	// getlastmodified moving forward for clients that cache by date.
	if stored.CreatedAt.After(modTime) {
		modTime = stored.CreatedAt
	}
	return &webDAVEntry{
		info: webDAVFileInfo{
			name:        name,
			size:        stored.Size,
			modTime:     modTime,
			contentType: mimetypex.Resolve(stored.MimeType, stored.Filename),
			// A stored version is immutable, so its ID is a strong validator that does not
			// expose a content hash.
			etag: `"` + strconv.FormatInt(stored.ID, 10) + `"`,
		},
		fileID: filex.ID,
		stored: stored,
	}, nil
}
