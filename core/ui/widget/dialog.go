package widget

import (
	"log"
	"strings"
)

// TODO DialogType or DialogLayout?
type DialogLayout int

const (
	DialogLayoutDefault DialogLayout = iota
	DialogLayoutStable
	DialogLayoutSideSheet
)

type DialogWidth int

const (
	DialogWidthDefault DialogWidth = iota
	DialogWidthWide
)

type Dialog struct {
	Widget[Dialog]
	HTMXAttrs

	// Mobile version is always fullscreen
	Layout DialogLayout
	Width  DialogWidth

	Headline      *Text
	SubmitLabel   *Text // TODO name?? PrimaryActionLabel??
	FormID        string
	HeaderActions []IWidget
	FooterActions []IWidget
	// CloseLabel  string

	// IsClosedByButtonOnly protects content that cannot be shown again against Escape and clicks
	// next to the dialog.
	IsClosedByButtonOnly bool

	IsOpenOnLoad bool
	// IsOpenOnLoadOnLargeScreens opens the dialog on load only from the lg breakpoint (1200px),
	// where side sheets are non-modal and fit beside the content.
	IsOpenOnLoadOnLargeScreens bool
	// Deprecated: should no longer be necessary with URL state
	KeepInDOMOnClose bool

	submitButton    *Button
	closeIconButton *IconButton
	closeButton     *Button

	// ContentID string // TODO or InnerID?
	Child IWidget
}

func (qq *Dialog) GetCloseIconButton() *IconButton {
	if qq.closeIconButton == nil {
		qq.closeIconButton = &IconButton{
			Icon:    "close",
			Tooltip: T("Close dialog"),
			// PopoverTarget:       qq.ID,
			// PopoverTargetAction: "hide",
		}
		if qq.IsSideSheetLayout() {
			qq.closeIconButton.Icon = "right_panel_close"
			qq.closeIconButton.CompactIcon = "close"
		}
	}
	return qq.closeIconButton
}
func (qq *Dialog) GetCloseIconButtonID() string {
	return qq.GetCloseIconButton().GetID()
}

func (qq *Dialog) GetCloseButton() *Button {
	if qq.closeButton == nil {
		qq.closeButton = &Button{
			Label: T("Close"),
		}
	}
	return qq.closeButton
}
func (qq *Dialog) GetCloseButtonID() string {
	return qq.GetCloseButton().GetID()
}

func (qq *Dialog) GetSubmitButton() *Button {
	if qq.SubmitLabel == nil {
		return nil
	}
	if qq.submitButton == nil {
		if qq.FormID == "" {
			form, isForm := qq.Child.(*Form)
			if isForm {
				qq.FormID = form.GetID()
			}
		}

		if qq.FormID == "" {
			log.Println("no form found")
		}

		qq.submitButton = &Button{
			Type:      "submit",
			Label:     qq.SubmitLabel,
			FormID:    qq.FormID,
			StyleType: ButtonStyleTypeTonal, // TODO okay? also on mobile?
		}
	}

	return qq.submitButton
}

// TODO nameing
func (qq *Dialog) IsStableLayout() bool {
	return qq.Layout == DialogLayoutStable
}
func (qq *Dialog) IsSideSheetLayout() bool {
	return qq.Layout == DialogLayoutSideSheet
}
func (qq *Dialog) IsDefaultLayout() bool {
	return qq.Layout == DialogLayoutDefault
}

func (qq *Dialog) IsWideWidth() bool {
	if qq.IsSideSheetLayout() {
		return false
	}
	return qq.Width == DialogWidthWide
}

func (qq *Dialog) GetClass() string {
	var classes []string

	return strings.Join(classes, " ")
}
