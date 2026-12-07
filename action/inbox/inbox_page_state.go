package inbox

type InboxPageState struct {
	UploadToken string `url:"upload_token,omitempty"`
	FilesListPartialState
	FilePartialState
}
