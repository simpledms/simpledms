package filesystem

import (
	"net/http"

	"github.com/simpledms/simpledms/util/e"
)

// NewFilenameError explains names that filenamex.IsAllowed rejects.
func NewFilenameError() *e.HTTPError {
	return e.NewHTTPErrorf(
		http.StatusBadRequest,
		"This name is not allowed. Use up to 255 characters, without / \\ : * ? \" < > |.",
	)
}

func newNameTakenError(name string) *e.HTTPError {
	return e.NewHTTPErrorf(http.StatusConflict, "«%s» already exists.", name)
}
