package common

import (
	"strings"

	"github.com/google/uuid"
)

// NewLoadMoreRowID returns the ID of a row that loads the next rows of a list when it gets visible.
// It is unique, because a morph would otherwise reuse the row when the list is replaced, for
// example by a search, and the row would load the rows of its old position.
func NewLoadMoreRowID(listID string) string {
	return listID + "LoadMore-" + uuid.NewString()
}

// IsLoadMoreRow reports whether a request comes from such a row of the list.
func IsLoadMoreRow(targetID, listID string) bool {
	return strings.HasPrefix(targetID, listID+"LoadMore-")
}
