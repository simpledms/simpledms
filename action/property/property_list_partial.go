package property

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/property"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type PropertyListPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewPropertyListPartial(infra *common.Infra, actions *Actions) *PropertyListPartial {
	config := actionx.NewConfig(
		actions.Route("property-list-partial"),
		true,
	)
	return &PropertyListPartial{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *PropertyListPartial) Data() *PropertyListPartialData {
	return &PropertyListPartialData{}
}

func (qq *PropertyListPartial) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	data, err := autil.FormData[PropertyListPartialData](rw, req, ctx)
	if err != nil {
		return err
	}

	return qq.infra.Renderer().Render(
		rw, ctx,
		qq.Widget(ctx, data),
	)
}

func (qq *PropertyListPartial) Widget(
	ctx ctxx.Context,
	data *PropertyListPartialData,
) renderable.Renderable {
	properties := ctx.TenantCtx().TTx.Property.Query().Order(property.ByName()).AllX(ctx)

	var items []*widget.ListItem

	for _, propertyx := range properties {
		items = append(items, &widget.ListItem{
			Headline:       widget.Tu(autil.PropertyLabel(propertyx)),
			SupportingText: widget.T(propertyx.Type.String()),
			Leading:        widget.NewIcon("list_alt"),
			ContextMenu:    NewPropertyContextMenuWidget(qq.actions).Widget(ctx, propertyx),
			/*Trailing: &wx.IconButton{
				Icon: "more_vert",
				// Children:  // TODO context menu
			},*/
		})
	}

	htmxAttrs := widget.HTMXAttrs{
		HxTrigger: event.HxTrigger(
			event.PropertyCreated,
			event.PropertyUpdated,
			event.PropertyDeleted,
		),
		HxPost:   qq.Endpoint(),
		HxVals:   util.JSON(data),
		HxTarget: "#" + qq.id(),
		HxSwap:   "outerHTML",
	}

	if len(items) == 0 {
		return &widget.Container{
			Widget: widget.Widget[widget.Container]{
				ID: qq.id(),
			},
			Child: &widget.EmptyState{
				Icon:     widget.NewIcon("tune"),
				Headline: widget.T("No fields available yet."),
				Actions: []widget.IWidget{
					&widget.Button{
						Icon:  widget.NewIcon("add"),
						Label: widget.T("Create field"),
						HTMXAttrs: qq.actions.CreatePropertyCmd.ModalLinkAttrs(
							qq.actions.CreatePropertyCmd.Data(""),
							"",
						),
					},
				},
			},
			HTMXAttrs: htmxAttrs,
		}
	}

	return &widget.List{
		Widget: widget.Widget[widget.List]{
			ID: qq.id(),
		},
		Children:  items,
		HTMXAttrs: htmxAttrs,
	}
}

func (qq *PropertyListPartial) id() string {
	return "propertyList"
}
