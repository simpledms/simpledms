package server

import (
	"errors"
	"io"
)

// webDAVArmingBody arms a commit hook when the request body is fully read, so the hook fires
// in finalization and not in the reservation that precedes body streaming.
type webDAVArmingBody struct {
	r      io.Reader
	driver *webDAVCommitHookDriver
}

func (qq *webDAVArmingBody) Read(p []byte) (int, error) {
	n, err := qq.r.Read(p)
	if errors.Is(err, io.EOF) {
		qq.driver.armed.Store(true)
	}
	return n, err
}
