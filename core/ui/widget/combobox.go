package widget

// Combobox is a menu selector whose input filters the menu items, used for navigation.
type Combobox struct {
	Widget[Combobox]
	Input    *Input // TODO embed?
	Menu     *Menu
	IsActive bool
	// NavigationAttrs splits the selected destination link from the dropdown button.
	NavigationAttrs *HTMXAttrs
	// Value is the navigation value of the NavigationAttrs destination, if it has a fixed one.
	Value string
	// HasSmallBadge marks the leading icon of a navigation selector, like NavigationRailItem.
	HasSmallBadge bool
	BadgeLabel    string
}

// GetNavigationAriaLabel names the badge of a navigation selector; it is empty without one.
func (qq *Combobox) GetNavigationAriaLabel() string {
	if !qq.HasSmallBadge || qq.BadgeLabel == "" {
		return ""
	}
	return qq.Input.Placeholder + ", " + qq.BadgeLabel
}

// HasMenuAlternatives reports whether the menu offers more than one enabled option.
func (qq *Combobox) HasMenuAlternatives() bool {
	if qq.Menu == nil {
		return false
	}
	options := 0
	for _, item := range qq.Menu.Items {
		if item == nil || item.IsDivider || item.IsSubheader || item.IsDisabled {
			continue
		}
		options++
		if options > 1 {
			return true
		}
	}
	return false
}

func (qq *Combobox) GetPopoverTarget() string {
	return qq.GetMenu().GetID()
}

func (qq *Combobox) GetMenu() *Menu {
	if qq.Menu == nil {
		qq.Menu = &Menu{}
	}
	qq.Menu.Position = PositionBottom
	return qq.Menu
}
