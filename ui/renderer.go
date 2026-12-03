package ui

import (
	"html/template"
	"log"
	"net/http"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/util/httpx"
)

type Renderer struct {
	templates *template.Template
}

func NewRenderer(templates *template.Template) *Renderer {
	return &Renderer{
		templates: templates,
	}
}

func (qq *Renderer) RenderX(rw httpx.ResponseWriter, ctx ctxx.Context, widgets ...renderable.Renderable) {
	err := qq.Render(rw, ctx, widgets...)
	if err != nil {
		panic(err)
	}
}

func (qq *Renderer) Render(rw httpx.ResponseWriter, ctx ctxx.Context, widgets ...renderable.Renderable) error {
	if isNavigationRailRefresh(ctx) {
		widgets = navigationRailsOnly(widgets)
	}
	widgets = append(widgets, rw.TakeRenderables()...)

	renderedOOBWidgetsOnly := true
	for _, widget := range widgets {
		if !widget.IsOOB() {
			renderedOOBWidgetsOnly = false
		}
	}
	if renderedOOBWidgetsOnly {
		// header must be set before any data is written, thus separate loop
		rw.Header().Set("HX-Reswap", "none")
	}

	for _, widget := range widgets {
		widget.SetContext(ctx)
		if ctx == nil {
			// don't log value because it could contain sensitive data, for example if
			// auth.ChangePasswordCmdData gets logged; see
			// https://github.com/simpledms/simpledms/security/code-scanning/9
			// for a concrete case
			log.Printf("ctx is nil, widget type was %T", widget)
		}

		err := qq.templates.ExecuteTemplate(rw, widget.TemplateName(), widget)
		if err != nil {
			rw.WriteHeader(http.StatusInternalServerError)
			log.Println(err)
			return err
		}
	}

	return nil
}

// navigationLayout is a page layout with the navigation rail.
type navigationLayout interface {
	NavigationRailWidget() *widget.NavigationRail
}

// isNavigationRailRefresh reports whether the navigation rail reloads itself from the current
// page, see NewNavigationRail. Only the rail triggers requests with its ID.
func isNavigationRailRefresh(ctx ctxx.Context) bool {
	if ctx == nil {
		return false
	}
	visitorCtx := ctx.VisitorCtx()
	return visitorCtx.HTMXTriggerID == widget.NavigationRailID &&
		visitorCtx.HTMXTargetID == widget.NavigationRailID
}

// navigationRailsOnly replaces page layouts by their rail, so that the rail refresh doesn't
// render the whole page, which can be large, for example with many Spaces. Other widgets
// are kept.
func navigationRailsOnly(widgets []renderable.Renderable) []renderable.Renderable {
	result := make([]renderable.Renderable, 0, len(widgets))
	for _, widgetx := range widgets {
		if layout, ok := widgetx.(navigationLayout); ok {
			if rail := layout.NavigationRailWidget(); rail != nil {
				result = append(result, rail)
				continue
			}
		}
		result = append(result, widgetx)
	}
	return result
}
