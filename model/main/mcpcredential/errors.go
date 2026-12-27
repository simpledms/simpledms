package mcpcredential

import (
	"net/http"

	"github.com/simpledms/simpledms/util/e"
)

func NewTemporarySessionError() *e.HTTPError {
	return e.NewHTTPErrorf(
		http.StatusForbidden,
		"Sign in again without «Temporary session» to manage MCP credentials.",
	)
}

func newInvalidLabelError() *e.HTTPError {
	return e.NewHTTPErrorf(
		http.StatusBadRequest,
		"Please enter a client label with at most %d characters.",
		maxLabelLength,
	)
}
