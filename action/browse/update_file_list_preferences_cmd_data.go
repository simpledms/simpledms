package browse

type UpdateFileListPreferencesCmdData struct {
	ViewMode      string `json:"ViewMode,omitempty"`
	BuiltInColumn string `json:"BuiltInColumn,omitempty"`
	ShowTags      *bool  `json:"ShowTags,omitempty"`
	PropertyID    int64  `json:"PropertyID,omitempty"`
	TagGroupID    int64  `json:"TagGroupID,omitempty"`
}
