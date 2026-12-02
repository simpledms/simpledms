package pluginx

import (
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
)

// ExtendMenuItemsHook adds system administration destinations. The navigation rail lists
// them in its System section and shows them to system administrators only; an item's
// RadioValue is its active navigation value.
type ExtendMenuItemsHook interface {
	ExtendMenuItems(ctx ctxx.Context, items []*wx.MenuItem) []*wx.MenuItem
}
