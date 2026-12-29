package webdav

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sync/atomic"

	"golang.org/x/net/webdav"
)

// webDAVReadFile serves one immutable stored version. Storage is encrypted and compressed and
// cannot seek, so Seek only moves the position. Storage is opened on the first read; a read
// behind the stream reopens it and a read ahead discards the gap, like the MCP download.
type webDAVReadFile struct {
	info           webDAVFileInfo
	open           func() (io.ReadCloser, error)
	reader         io.ReadCloser
	position       int64
	streamPosition int64
	// hasReadError is atomic because http.ServeContent reads several ranges in a goroutine
	hasReadError atomic.Bool
}

// Read remembers errors, because http.ServeContent does not report them.
func (qq *webDAVReadFile) Read(p []byte) (int, error) {
	n, err := qq.read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		log.Println(err)
		qq.hasReadError.Store(true)
	}
	return n, err
}

func (qq *webDAVReadFile) read(p []byte) (int, error) {
	if qq.position >= qq.info.size {
		return 0, io.EOF
	}
	if qq.reader != nil && qq.streamPosition > qq.position {
		if err := qq.Close(); err != nil {
			return 0, err
		}
	}
	if qq.reader == nil {
		reader, err := qq.open()
		if err != nil {
			return 0, err
		}
		qq.reader = reader
		qq.streamPosition = 0
	}
	if gap := qq.position - qq.streamPosition; gap > 0 {
		if _, err := io.CopyN(io.Discard, qq.reader, gap); err != nil {
			return 0, fmt.Errorf("skip to read position: %w", err)
		}
		qq.streamPosition = qq.position
	}
	n, err := qq.reader.Read(p)
	qq.position += int64(n)
	qq.streamPosition += int64(n)
	return n, err
}

func (qq *webDAVReadFile) Seek(offset int64, whence int) (int64, error) {
	next := offset
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		next += qq.position
	case io.SeekEnd:
		next += qq.info.size
	default:
		return 0, errors.New("invalid seek whence")
	}
	if next < 0 {
		return 0, errors.New("negative seek position")
	}
	qq.position = next
	return next, nil
}

func (qq *webDAVReadFile) Close() error {
	if qq.reader == nil {
		return nil
	}
	err := qq.reader.Close()
	qq.reader = nil
	return err
}

func (qq *webDAVReadFile) Stat() (os.FileInfo, error)         { return qq.info, nil }
func (qq *webDAVReadFile) Readdir(int) ([]os.FileInfo, error) { return nil, os.ErrInvalid }
func (qq *webDAVReadFile) Write([]byte) (int, error)          { return 0, os.ErrPermission }

var _ webdav.File = (*webDAVReadFile)(nil)
