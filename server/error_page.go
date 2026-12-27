package server

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/uix/partial"
	route2 "github.com/simpledms/simpledms/ui/uix/route"
)

// newErrorPage has no navigation because the failed request may not have a usable context.
func newErrorPage(ctx ctxx.Context, message *widget.Text) *widget.Base {
	return partial.NewBase(
		widget.Tuf("%s | SimpleDMS", widget.T("Error").String(ctx)),
		&widget.MainLayout{
			Content: &widget.NarrowLayout{
				Content: &widget.EmptyState{
					Icon:     widget.NewIcon("warning"),
					Headline: message.SetWrap(),
					Actions: []widget.IWidget{
						&widget.Link{
							Href:  route2.Dashboard(),
							Child: widget.T("Go to dashboard"),
						},
					},
				},
			},
		},
	)
}
