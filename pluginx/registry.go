package pluginx

import (
	"sync"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
)

type Registry struct {
	mu      sync.RWMutex
	plugins []Plugin
}

func NewRegistry() *Registry {
	return &Registry{}
}

func (qq *Registry) SetPlugins(plugins ...Plugin) {
	qq.mu.Lock()
	defer qq.mu.Unlock()
	qq.plugins = append([]Plugin(nil), plugins...)
}

func (qq *Registry) Plugins() []Plugin {
	qq.mu.RLock()
	defer qq.mu.RUnlock()
	return append([]Plugin(nil), qq.plugins...)
}

// TODO add Position argument and call multiple times for different positions?
func (qq *Registry) ExtendMenuItems(ctx ctxx.Context, items []*widget.MenuItem) []*widget.MenuItem {
	for _, plugin := range qq.Plugins() {
		hook, ok := plugin.(ExtendMenuItemsHook)
		if !ok {
			continue
		}
		// TODO does this work correctly if multiple plugins are registered?
		items = hook.ExtendMenuItems(ctx, items)
	}
	return items
}

func (qq *Registry) ExtendNavigationRailFooterItems(
	ctx ctxx.Context,
	items []*widget.NavigationRailItem,
	active string,
) []*widget.NavigationRailItem {
	for _, plugin := range qq.Plugins() {
		hook, ok := plugin.(ExtendNavigationRailFooterItemsHook)
		if !ok {
			continue
		}
		items = hook.ExtendNavigationRailFooterItems(ctx, items, active)
	}
	return items
}
