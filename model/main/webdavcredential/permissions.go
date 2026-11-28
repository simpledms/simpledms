package webdavcredential

import (
	"net/http"

	"github.com/simpledms/simpledms/util/e"
)

// Permissions are the immutable WebDAV capabilities a credential owner chose at creation. They
// narrow, but never extend, the owner's current Space access.
type Permissions struct {
	CanUploadToInbox bool
	CanReadInbox     bool
	CanReadFiles     bool
}

// NewPermissions rejects a credential that could do nothing.
func NewPermissions(canUploadToInbox, canReadInbox, canReadFiles bool) (Permissions, error) {
	if !canUploadToInbox && !canReadInbox && !canReadFiles {
		return Permissions{}, e.NewHTTPErrorf(
			http.StatusBadRequest,
			"Select at least one permission.",
		)
	}
	return Permissions{
		CanUploadToInbox: canUploadToInbox,
		CanReadInbox:     canReadInbox,
		CanReadFiles:     canReadFiles,
	}, nil
}

// HasInbox reports whether the Inbox collection is part of the credential's namespace.
func (qq Permissions) HasInbox() bool {
	return qq.CanUploadToInbox || qq.CanReadInbox
}

// IsReadOnly reports whether the credential cannot change anything.
func (qq Permissions) IsReadOnly() bool {
	return !qq.CanUploadToInbox
}
