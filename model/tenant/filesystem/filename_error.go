package filesystem

import (
	"net/http"

	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/filenamex"
)

// NewFilenameError explains why filenamex.IsAllowed rejects the name.
func NewFilenameError(filename string) *e.HTTPError {
	if filenamex.IsTooLong(filename) {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"This name is too long. Characters such as ä, é and emojis count more than once.",
		)
	}
	if filenamex.IsReserved(filename) {
		return e.NewHTTPErrorf(
			http.StatusBadRequest,
			"«%s» is a reserved name on Windows. Please choose another one.",
			filename,
		)
	}
	return e.NewHTTPErrorf(
		http.StatusBadRequest,
		"This name is not allowed. Use up to 255 characters, without / \\ : * ? \" < > |.",
	)
}

func newNameTakenError(name string) *e.HTTPError {
	return e.NewHTTPErrorf(http.StatusConflict, "«%s» already exists.", name)
}
