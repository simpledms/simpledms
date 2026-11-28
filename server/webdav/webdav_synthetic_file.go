package webdav

import (
	"io"
	"os"

	"golang.org/x/net/webdav"
)

// webDAVSyntheticFile is the no-op placeholder that LOCK opens for a missing path.
type webDAVSyntheticFile struct {
	info webDAVFileInfo
}

func (qq *webDAVSyntheticFile) Close() error                       { return nil }
func (qq *webDAVSyntheticFile) Read([]byte) (int, error)           { return 0, io.EOF }
func (qq *webDAVSyntheticFile) Seek(int64, int) (int64, error)     { return 0, nil }
func (qq *webDAVSyntheticFile) Stat() (os.FileInfo, error)         { return qq.info, nil }
func (qq *webDAVSyntheticFile) Write(p []byte) (int, error)        { return len(p), nil }
func (qq *webDAVSyntheticFile) Readdir(int) ([]os.FileInfo, error) { return nil, nil }

var _ webdav.File = (*webDAVSyntheticFile)(nil)
