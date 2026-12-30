package partial

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/util/httpx"
)

type Basex struct {
}

// NewPage returns the whole document for a normal visit. For HTMX, which replaces only the content,
// it returns the content and adds the title that HTMX sets on the browser tab to the response.
func NewPage(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	title *widget.Text,
	child renderable.Renderable,
) renderable.Renderable {
	pageTitle := widget.Tuf("%s | SimpleDMS", title.String(ctx))
	if req.Header.Get("HX-Request") == "" {
		return NewBase(pageTitle, child)
	}
	rw.AddRenderables(&widget.PageTitle{Title: pageTitle})
	return child
}

func NewBase(title *widget.Text, child widget.IWidget) *widget.Base {
	return &widget.Base{
		Title: title,
		Content: []widget.IWidget{
			child,
		},
		Children: []widget.IWidget{
			&widget.Container{
				Widget: widget.Widget[widget.Container]{
					ID: "popovers",
				},
			},
		},
	}
}
