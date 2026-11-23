package common

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ui/uix/event"
)

// Sort orders of the Browse and Inbox file lists, as used in the sort_by URL parameter.
const (
	SortByNewestFirst = "newestFirst"
	SortByOldestFirst = "oldestFirst"
	SortByName        = "name"
	SortByRank        = "rank"
)

type SortListContextMenuWidget struct{}

func NewSortListContextMenuWidget() *SortListContextMenuWidget {
	return &SortListContextMenuWidget{}
}

// Widget marks defaultSortBy as selected while sortBy is empty.
func (qq *SortListContextMenuWidget) Widget(
	sortBy string,
	defaultSortBy string,
	hasActiveSearch bool,
) *widget.Menu {
	var items []*widget.MenuItem
	if hasActiveSearch {
		items = append(
			items,
			&widget.MenuItem{
				Label:          widget.T("Best match"),
				RadioGroupName: "SortBy",
				RadioValue:     SortByRank,
				IsSelected:     sortBy == SortByRank,
				HTMXAttrs: widget.HTMXAttrs{
					HxOn: event.SortByUpdated.UnsafeHxOnWithQueryParamAndValue(
						"click",
						"sort_by",
						SortByRank,
					),
				},
			},
			&widget.MenuItem{IsDivider: true},
		)
	}

	isSelected := func(value string) bool {
		return sortBy == value || (sortBy == "" && value == defaultSortBy)
	}
	items = append(items,
		qq.sortMenuItem(widget.T("Newest first"), SortByNewestFirst, isSelected(SortByNewestFirst)),
		qq.sortMenuItem(widget.T("Oldest first"), SortByOldestFirst, isSelected(SortByOldestFirst)),
		qq.sortMenuItem(widget.T("Sort by name"), SortByName, isSelected(SortByName)),
	)

	return &widget.Menu{
		Widget: widget.Widget[widget.Menu]{
			ID: "sortBy",
		},
		Position: widget.PositionLeft,
		Items:    items,
	}
}

func (qq *SortListContextMenuWidget) sortMenuItem(
	label *widget.Text,
	sortBy string,
	isSelected bool,
) *widget.MenuItem {
	return &widget.MenuItem{
		Label:          label,
		RadioGroupName: "SortBy",
		RadioValue:     sortBy,
		IsSelected:     isSelected,
		HTMXAttrs: widget.HTMXAttrs{
			HxOn: event.SortByUpdated.UnsafeHxOnWithQueryParamAndValue(
				"click",
				"sort_by",
				sortBy,
			),
		},
	}
}
