package webdav

import (
	"io"
	"os"

	"golang.org/x/net/webdav"
)

// webDAVDirectory lists its entries only when x/net/webdav reads them, because PROPFIND also
// opens every listed folder just to stat it.
type webDAVDirectory struct {
	info    webDAVFileInfo
	list    func() ([]os.FileInfo, error)
	entries []os.FileInfo
	loaded  bool
	offset  int
}

func (qq *webDAVDirectory) Close() error                   { return nil }
func (qq *webDAVDirectory) Read([]byte) (int, error)       { return 0, io.EOF }
func (qq *webDAVDirectory) Seek(int64, int) (int64, error) { return 0, nil }
func (qq *webDAVDirectory) Stat() (os.FileInfo, error)     { return qq.info, nil }
func (qq *webDAVDirectory) Write([]byte) (int, error)      { return 0, os.ErrPermission }
func (qq *webDAVDirectory) Readdir(count int) ([]os.FileInfo, error) {
	if !qq.loaded {
		entries, err := qq.list()
		if err != nil {
			return nil, err
		}
		qq.entries = entries
		qq.loaded = true
	}
	if count <= 0 {
		entries := qq.entries[qq.offset:]
		qq.offset = len(qq.entries)
		return entries, nil
	}
	if qq.offset >= len(qq.entries) {
		return nil, io.EOF
	}
	end := min(qq.offset+count, len(qq.entries))
	entries := qq.entries[qq.offset:end]
	qq.offset = end
	return entries, nil
}

var _ webdav.File = (*webDAVDirectory)(nil)
