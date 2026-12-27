package webdav

import (
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/tenant/filesystem"
)

// webDAVReservation is the hidden state of a PUT between its first byte and its finalization.
type webDAVReservation struct {
	resourceID int64
	prepared   *filesystem.PreparedUpload
	uploadCtx  *ctxx.SpaceContext
	// nilablePreviousAlias pointed to the file that the credential last uploaded to the same path,
	// which may still wait in the Inbox.
	nilablePreviousAlias *enttenant.WebDAVResource
}
