package util

import (
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/util/httpx"
)

// PreparedWrite runs after the router has authenticated the request again in a fresh
// write transaction. It must recheck any mutable state read during preparation.
type PreparedWrite = func(httpx.ResponseWriter, *httpx.Request, ctxx.Context) error

type WritePreparer interface {
	PrepareWrite(httpx.ResponseWriter, *httpx.Request, ctxx.Context) (PreparedWrite, error)
}

// RunPrepared handles callers that already manage their own transaction.
func RunPrepared(cmd WritePreparer, rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	write, err := cmd.PrepareWrite(rw, req, ctx)
	if err != nil {
		return err
	}
	return write(rw, req, ctx)
}
