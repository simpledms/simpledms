package filesystem

import (
	"net/http"

	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/fileutil"
)

const storageLimitMessage = "There is not enough storage left. The organization uses %s of %s. Permanently delete files or ask an owner to change the plan."

func NewStorageLimitError(usedBytes, limitBytes int64) *e.HTTPError {
	return e.NewHTTPErrorf(
		http.StatusRequestEntityTooLarge,
		storageLimitMessage,
		fileutil.FormatSize(usedBytes),
		fileutil.FormatSize(limitBytes),
	)
}

// IsStorageLimitError tells a full organization from a file that exceeds the upload limit. Both
// have the same status code.
func IsStorageLimitError(err *e.HTTPError) bool {
	return err.MessageFormat() == storageLimitMessage
}
