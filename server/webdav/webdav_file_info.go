package webdav

import (
	"context"
	"os"
	"time"

	"golang.org/x/net/webdav"
)

type webDAVFileInfo struct {
	name    string
	size    int64
	isDir   bool
	modTime time.Time
	// contentType and etag come from the stored version, so PROPFIND never opens storage to
	// sniff content. They are empty for structural resources and uploads.
	contentType string
	etag        string
}

func (qq webDAVFileInfo) Name() string { return qq.name }
func (qq webDAVFileInfo) Size() int64  { return qq.size }
func (qq webDAVFileInfo) Mode() os.FileMode {
	if qq.isDir {
		return os.ModeDir | 0555
	}
	return 0444
}

func (qq webDAVFileInfo) ModTime() time.Time {
	if qq.modTime.IsZero() {
		return time.Unix(0, 0).UTC()
	}
	return qq.modTime
}
func (qq webDAVFileInfo) IsDir() bool { return qq.isDir }
func (qq webDAVFileInfo) Sys() any    { return nil }

func (qq webDAVFileInfo) ContentType(context.Context) (string, error) {
	if qq.contentType == "" {
		return "", webdav.ErrNotImplemented
	}
	return qq.contentType, nil
}

func (qq webDAVFileInfo) ETag(context.Context) (string, error) {
	if qq.etag == "" {
		return "", webdav.ErrNotImplemented
	}
	return qq.etag, nil
}

var (
	_ webdav.ContentTyper = webDAVFileInfo{}
	_ webdav.ETager       = webDAVFileInfo{}
)
