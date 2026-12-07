package inbox

type FilePartialState struct {
	// ListFilesPartialState
	ActiveTab  string `url:"tab,omitempty"`
	PreviewTab string `url:"preview_tab,omitempty"`
}
