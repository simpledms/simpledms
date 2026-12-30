package widget

// TODO add link capabilities on button? otherwise it's always used with Link or Form
// TODO merge with Button?
type IconButton struct {
	Widget[IconButton]
	HTMXAttrs

	Icon                string
	CompactIcon         string
	SideSheetID         string
	PopoverTarget       string
	PopoverTargetAction string
	// HasPopupMenu marks PopoverTarget as a menu; the context menu runtime keeps aria-expanded
	// in sync.
	HasPopupMenu bool
	ReplaceURL   string
	// DownloadURL makes the button a link that downloads the file as DownloadFilename.
	DownloadURL      string
	DownloadFilename string

	Tooltip *Text
	// Label is an accessible name, not visible button text.
	Label      *Text
	IsToggle   bool
	IsSelected bool

	Children IWidget // used for menu // TODO get rid of label and icon?
}

func NewSideSheetIconButton(id string, tooltip *Text) *IconButton {
	return &IconButton{Icon: "right_panel_open", CompactIcon: "dialogs", SideSheetID: id, Tooltip: tooltip, HTMXAttrs: HTMXAttrs{DialogID: id}}
}

func NewFilterIconButton(id string, tooltip *Text, selected bool, attrs HTMXAttrs) *IconButton {
	return &IconButton{Icon: "right_panel_open", CompactIcon: "filter_list", SideSheetID: id, Tooltip: tooltip, Label: tooltip, IsSelected: selected, HTMXAttrs: attrs}
}

func (qq *IconButton) IsLink() bool {
	return qq.DownloadURL != "" || qq.HTMXAttrs.IsPageLink()
}

// necessary to ship large script only if needed
func (qq *IconButton) HasMenu() bool {
	_, hasMenu := qq.Children.(*Menu)
	return hasMenu
}

// GetAccessibleName prevents that screen readers announce the name of the icon.
func (qq *IconButton) GetAccessibleName() *Text {
	if qq.Label != nil {
		return qq.Label
	}
	if qq.Tooltip == nil && qq.HasMenu() {
		return T("Actions")
	}
	return qq.Tooltip
}

func (qq *IconButton) GetPopoverTarget() string {
	if qq.PopoverTarget != "" {
		return qq.PopoverTarget
	}
	if menu, hasMenu := qq.Children.(*Menu); hasMenu {
		return menu.GetID()
	}
	return ""
}
