package spaces

import (
	"strings"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
)

// firstSpaceNameSuggestions offers the organization's name, if it has one, and names for a
// private and a default Space, each once.
func firstSpaceNameSuggestions(ctx ctxx.Context, tenantName string) []string {
	candidates := []string{
		strings.TrimSpace(tenantName),
		widget.T("Private").String(ctx),
		widget.T("Default").String(ctx),
	}
	seen := make(map[string]bool, len(candidates))
	suggestions := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		key := strings.ToLower(candidate)
		if candidate == "" || seen[key] {
			continue
		}
		seen[key] = true
		suggestions = append(suggestions, candidate)
	}
	return suggestions
}
