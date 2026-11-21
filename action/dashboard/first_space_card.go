package dashboard

import (
	"strings"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entmain"
)

// firstSpaceCard is shown to owners of an organization without Spaces, which is how new
// organizations start. It explains what a Space is and opens the create dialog, either with
// a suggested name or empty.
func (qq *DashboardCardsPartial) firstSpaceCard(ctx ctxx.Context, tenantx *entmain.Tenant) *widget.Card {
	tenantID := tenantx.PublicID.String()
	createSpaceDialog := qq.actions.Spaces.CreateSpaceDialog

	var suggestions []widget.IWidget
	for _, name := range firstSpaceNameSuggestions(ctx, tenantx.Name) {
		suggestions = append(suggestions, &widget.AssistChip{
			Label:     widget.Tu(name),
			HTMXAttrs: createSpaceDialog.ModalLinkAttrs(tenantID, createSpaceDialog.Data(name, "")),
		})
	}

	return &widget.Card{
		Style:    widget.CardStyleFilled,
		Headline: widget.H(widget.HeadingTypeTitleLg, widget.T("Create your first Space")),
		Subhead:  widget.T("Space"),
		SupportingText: widget.T("A Space keeps the documents of one area together, such as your " +
			"company, a department, or your private documents. Choose a suggested name or enter your own."),
		Content: &widget.ChipBar{Children: suggestions},
		Actions: []*widget.Button{{
			Label:     widget.T("Create Space"),
			StyleType: widget.ButtonStyleTypeTonal,
			HTMXAttrs: createSpaceDialog.ModalLinkAttrs(tenantID, createSpaceDialog.Data("", "")),
		}},
	}
}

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
