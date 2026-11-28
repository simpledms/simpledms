package util

import "github.com/simpledms/simpledms/core/ui/widget"

// OCRInfoListItem returns a dialog link after the text extraction named by headline succeeds.
func OCRInfoListItem(
	headline *widget.Text,
	hasSuccess bool,
	succeededAt *widget.Text,
	dialogAttrs widget.HTMXAttrs,
) *widget.ListItem {
	item := &widget.ListItem{
		Headline:       headline,
		SupportingText: succeededAt,
	}
	if !hasSuccess {
		return item
	}

	item.HTMXAttrs = dialogAttrs
	item.Trailing = widget.NewIcon("visibility")
	return item
}
