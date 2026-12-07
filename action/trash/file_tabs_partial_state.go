package trash

type FileTabsPartialState struct {
	ActiveTab       string `url:"tab,omitempty"`
	ActiveSideSheet string `url:"side_sheet,omitempty"`
}
