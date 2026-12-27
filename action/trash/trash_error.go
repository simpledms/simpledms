package trash

import (
	"errors"
	"net/http"

	trashmodel "github.com/simpledms/simpledms/model/tenant/trash"
	"github.com/simpledms/simpledms/util/e"
)

// trashError turns the errors of the Trash service into messages for users.
func trashError(err error) error {
	switch {
	case errors.Is(err, trashmodel.ErrPermanentDeletionNotAllowed):
		return e.NewHTTPErrorf(
			http.StatusForbidden,
			"Your organization does not allow deleting files permanently.",
		)
	case errors.Is(err, trashmodel.ErrFileNotInTrash):
		return e.NewHTTPErrorf(http.StatusNotFound, "The file is not in the Trash anymore.")
	}
	return err
}
