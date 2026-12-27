package documenttype

import (
	"fmt"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/attribute"
	"github.com/simpledms/simpledms/db/enttenant/property"
	documenttypemodel "github.com/simpledms/simpledms/model/tenant/documenttype"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type AddPropertyAttributeCmd struct {
	infra   *common.Infra
	Actions *Actions
	*actionx.Config
	*autil.FormHelper[AddPropertyAttributeCmdData]
}

func NewAddPropertyAttributeCmd(infra *common.Infra, actions *Actions) *AddPropertyAttributeCmd {
	config := actionx.NewConfig(
		actions.Route("add-property-cmd"),
		false,
	)
	formHelper := autil.NewFormHelperX[AddPropertyAttributeCmdData](
		infra,
		config,
		widget.T("Add field attribute"),
		widget.T("Add"),
	)
	return &AddPropertyAttributeCmd{
		infra:      infra,
		Actions:    actions,
		Config:     config,
		FormHelper: formHelper,
	}
}

func (qq *AddPropertyAttributeCmd) Data(documentTypeID int64) *AddPropertyAttributeCmdData {
	return &AddPropertyAttributeCmdData{
		DocumentTypeID: documentTypeID,
	}
}

func (qq *AddPropertyAttributeCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[AddPropertyAttributeCmdFormData](rw, req, ctx)
	if err != nil {
		return err
	}

	documentTypex, err := documenttypemodel.QueryByID(
		ctx,
		ctx.SpaceCtx().Space.ID,
		data.DocumentTypeID,
	)
	if err != nil {
		return err
	}

	_, err = documentTypex.CreatePropertyAttribute(ctx, data.PropertyID, data.IsNameGiving)
	if err != nil {
		return err
	}

	rw.Header().Set("HX-Reswap", "none")
	rw.Header().Set("HX-Trigger", event.DocumentTypeAttributeCreated.String()) // TODO okay?

	return qq.infra.Renderer().Render(
		rw,
		ctx,
		widget.NewSnackbarf("Attribute added."),
	)
}

func (qq *AddPropertyAttributeCmd) FormHandler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	data, err := autil.FormDataX[AddPropertyAttributeCmdFormData](rw, req, ctx, true)
	if err != nil {
		return err
	}

	// TODO state?

	hxTarget := req.URL.Query().Get("hx-target")
	wrapper := req.URL.Query().Get("wrapper")

	return qq.infra.Renderer().Render(rw, ctx,
		qq.Form(
			ctx,
			data,
			actionx.ResponseWrapper(wrapper),
			hxTarget,
		),
	)
}

func (qq *AddPropertyAttributeCmd) Form(
	ctx ctxx.Context,
	data *AddPropertyAttributeCmdFormData,
	wrapper actionx.ResponseWrapper,
	hxTarget string,
) renderable.Renderable {
	addedPropertyIDs := ctx.SpaceCtx().TTx.Attribute.Query().
		Where(
			attribute.SpaceID(ctx.SpaceCtx().Space.ID),
			attribute.DocumentTypeID(data.DocumentTypeID),
		).
		QueryProperty().
		IDsX(ctx)
	properties := ctx.SpaceCtx().Space.QueryProperties().
		Where(property.IDNotIn(addedPropertyIDs...)).
		Order(property.ByName()).
		AllX(ctx)
	if len(properties) == 0 {
		return autil.WrapWidgetWithID(
			widget.T("Add field attribute"),
			nil,
			&widget.EmptyState{
				Headline: widget.T("No unassigned fields available."),
				Actions: []widget.IWidget{
					&widget.Button{
						Label: widget.T("Manage fields"),
						Icon:  widget.NewIcon("tune"),
						HTMXAttrs: widget.HTMXAttrs{
							HxGet: route.ManageProperties(
								ctx.SpaceCtx().TenantID, ctx.SpaceCtx().SpaceID,
							),
							HxOn: event.CloseDialog.HxOn("click"),
						},
					},
				},
			},
			wrapper,
			widget.DialogLayoutStable,
			qq.popoverID(),
			"",
		)
	}

	form := &widget.Form{
		Widget: widget.Widget[widget.Form]{
			ID: qq.formID(),
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.Endpoint(),
			HxSwap: "none",
		},
		Children: []widget.IWidget{
			&widget.Container{
				GapY: true,
				Child: []widget.IWidget{
					widget.NewFormFields(ctx, data),
					qq.propertyList(properties),
				},
			},
		},
	}

	return autil.WrapWidgetWithID(
		widget.T("Add field attribute"),
		widget.T("Add"),
		form,
		wrapper,
		widget.DialogLayoutStable,
		qq.popoverID(),
		qq.formID(),
	)

}

func (qq *AddPropertyAttributeCmd) popoverID() string {
	return "addPropertyAttributePopover"
}

func (qq *AddPropertyAttributeCmd) formID() string {
	return "addPropertyAttributeForm"
}

func (qq *AddPropertyAttributeCmd) propertyList(properties []*enttenant.Property) widget.IWidget {
	// TODO implement pagination
	var items []*widget.ListItem
	for _, propertyx := range properties {
		items = append(items, &widget.ListItem{
			RadioGroupName: "PropertyID",
			RadioValue:     fmt.Sprintf("%d", propertyx.ID),
			Headline:       widget.Tu(autil.PropertyLabel(propertyx)),
			SupportingText: widget.T(propertyx.Type.String()),
			Leading:        widget.NewIcon("tune"),
		})
	}

	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.propertyListID(),
		},
		Children: &widget.List{
			Children: items,
		},
	}
}

func (qq *AddPropertyAttributeCmd) propertyListID() string {
	return "propertyList"
}
