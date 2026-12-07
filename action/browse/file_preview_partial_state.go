package browse

type FilePreviewPartialState struct {
	ListDirPartialState
	ActiveTab  string `url:"tab,omitempty"`
	PreviewTab string `url:"preview_tab,omitempty"`
}
