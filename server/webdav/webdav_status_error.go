package webdav

const (
	webDAVUploadPathRule    = "Files can only be uploaded directly to /Inbox/."
	webDAVRenamePathRule    = "Files can only be renamed within /Inbox/."
	webDAVUploadRunning     = "Another upload with this name is in progress."
	webDAVUploadInterrupted = "The upload was interrupted. Please upload the file again."
	webDAVRenameRefused     = "Only a file that was uploaded with this credential and is still in " +
		"the Inbox can be renamed."
)

// webDAVStatusError is shown to the client unless the status reports a failure of the server.
type webDAVStatusError struct {
	status int
	msg    string
}

func (qq webDAVStatusError) Error() string { return qq.msg }
