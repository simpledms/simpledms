package widget

const (
	MaxCompactNavigationRailItems   = 4
	MaxCollapsedNavigationRailItems = 7
)

// NavigationRailID is the ID of the rail's element, which is also the bar on small screens.
const NavigationRailID = "navigationRailAndBar"

type NavigationRail struct {
	Widget[NavigationRail]
	HTMXAttrs
	MenuBtn        *IconButton
	FABs           []*FloatingActionButton
	Action         IWidget
	ActionExpanded IWidget
	// ExpandedSelector chooses the section of the expanded rail; the collapsed rail has none.
	ExpandedSelector IWidget
	CompactItems     []*NavigationRailItem
	TopItems         []*NavigationRailItem
	Items            []*NavigationRailItem
	FooterItems      []*NavigationRailItem

	activeValue string
}

func (qq *NavigationRail) GetItems() []*NavigationRailItem {
	return qq.Items
}

func (qq *NavigationRail) CollapsedItems() []*NavigationRailItem {
	return qq.limitedItems(MaxCollapsedNavigationRailItems)
}

func (qq *NavigationRail) ExpandedItems() []*NavigationRailItem {
	items := qq.GetItems()
	expandedItems := make([]*NavigationRailItem, 0, len(items))
	for _, item := range items {
		if item == nil || item.IsCollapsedOnly {
			continue
		}
		expandedItems = append(expandedItems, item)
	}
	return expandedItems
}

func (qq *NavigationRail) CompactNavigationItems() []*NavigationRailItem {
	if len(qq.CompactItems) > 0 {
		return qq.CompactItems
	}
	return qq.limitedItems(MaxCompactNavigationRailItems)
}

func (qq *NavigationRail) limitedItems(limit int) []*NavigationRailItem {
	items := make([]*NavigationRailItem, 0, limit)
	for _, item := range qq.GetItems() {
		if item == nil || item.IsGroup() || item.IsSubheader || item.IsExpandedOnly {
			continue
		}
		items = append(items, item)
		if len(items) == limit {
			break
		}
	}
	return items
}

func (qq *NavigationRail) SetActiveValue(value string) {
	if value == "" || qq.activeValue == value {
		return
	}
	qq.activeValue = value
	qq.clearActiveItems()
	qq.setActiveValueOnItems(value, qq.GetItems())
	qq.setActiveValueOnItems(value, qq.CompactItems)
	qq.setActiveValueOnItems(value, qq.TopItems)
	qq.setActiveValueOnItems(value, qq.FooterItems)

	// The selector stands for the selected section's own page, such as the account page.
	if selector, ok := qq.ExpandedSelector.(*Combobox); ok && selector != nil {
		selector.IsActive = selector.Value != "" && selector.Value == value
	}
}

func (qq *NavigationRail) clearActiveItems() {
	for _, item := range qq.GetItems() {
		item.ClearActive()
	}
	for _, item := range qq.CompactItems {
		item.ClearActive()
	}
	for _, item := range qq.TopItems {
		item.ClearActive()
	}
	for _, item := range qq.FooterItems {
		item.ClearActive()
	}
}

func (qq *NavigationRail) setActiveValueOnItems(value string, items []*NavigationRailItem) {
	for _, item := range items {
		if item.SetActiveValue(value) {
			return
		}
	}
}
