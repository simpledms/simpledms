package partial

import (
	"github.com/simpledms/simpledms/core/ui/widget"
)

// organizationMenuGroup holds an organization's own page, if initialized, and its Spaces.
type organizationMenuGroup struct {
	name   string
	page   *widget.MenuItem
	spaces []*widget.MenuItem
}
