package browse

import (
	"fmt"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/property"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type AddFilePropertyValueDialog struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewAddFilePropertyValueDialog(infra *common.Infra, actions *Actions) *AddFilePropertyValueDialog {
	config := actionx.NewConfig(
		actions.Route("add-file-property-value-dialog"),
		true,
	).SetUsesSeparatedCmd(true)
	return &AddFilePropertyValueDialog{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *AddFilePropertyValueDialog) Data(fileID string, propertyID int64) *AddFilePropertyValueCmdData {
	return &AddFilePropertyValueCmdData{
		FileID:     fileID,
		PropertyID: propertyID,
	}
}

func (qq *AddFilePropertyValueDialog) ModalLinkAttrs(data *AddFilePropertyValueCmdData, hxTargetForm string) widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxPost:        qq.FormEndpointWithParams(actionx.ResponseWrapperDialog, hxTargetForm),
		HxVals:        util.JSON(data),
		LoadInPopover: true,
	}
}

func (qq *AddFilePropertyValueDialog) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	return qq.FormHandler(rw, req, ctx)
}

func (qq *AddFilePropertyValueDialog) FormHandler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	data, err := autil.FormDataX[AddFilePropertyValueCmdFormData](rw, req, ctx, true)
	if err != nil {
		return err
	}

	wrapper := req.URL.Query().Get("wrapper")

	return qq.infra.Renderer().Render(rw, ctx,
		qq.Form(ctx, data, actionx.ResponseWrapper(wrapper)),
	)
}

func (qq *AddFilePropertyValueDialog) Form(
	ctx ctxx.Context,
	data *AddFilePropertyValueCmdFormData,
	wrapper actionx.ResponseWrapper,
) renderable.Renderable {
	propertyx := ctx.SpaceCtx().Space.QueryProperties().Where(property.ID(data.PropertyID)).OnlyX(ctx)

	var valueField widget.IWidget

	switch propertyx.Type {
	case fieldtype.Text:
		valueField = &widget.TextField{
			Label:      widget.Tu(autil.PropertyLabel(propertyx)),
			Name:       "TextValue",
			Type:       "text",
			IsRequired: true,
		}
	case fieldtype.Number:
		valueField = &widget.TextField{
			Label:      widget.Tu(autil.PropertyLabel(propertyx)),
			Name:       "NumberValue",
			Type:       "number",
			IsRequired: true,
		}
	case fieldtype.Money:
		valueField = &widget.TextField{
			Label:      widget.Tu(autil.PropertyLabel(propertyx)),
			Name:       "MoneyValue",
			Type:       amountFieldType,
			InputMode:  "decimal",
			IsRequired: true,
		}
	case fieldtype.Date:
		valueField = &widget.TextField{
			Label:      widget.Tu(autil.PropertyLabel(propertyx)),
			Name:       "DateValue",
			Type:       "date",
			IsRequired: true,
		}
	case fieldtype.Checkbox:
		valueField = &widget.Checkbox{
			Label: widget.Tu(autil.PropertyLabel(propertyx)),
			Name:  "CheckboxValue",
		}
	default:
		valueField = widget.T("Unsupported field type.")
	}

	form := &widget.Form{
		Widget: widget.Widget[widget.Form]{
			ID: qq.formID(),
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.actions.AddFilePropertyValueCmd.Endpoint(),
			HxSwap: "none",
		},
		Children: []widget.IWidget{
			&widget.Container{
				GapY: true,
				Child: []widget.IWidget{
					&widget.TextField{
						Name:         "FileID",
						Type:         "hidden",
						DefaultValue: data.FileID,
					},
					&widget.TextField{
						Name:         "PropertyID",
						Type:         "hidden",
						DefaultValue: fmt.Sprintf("%d", data.PropertyID),
					},
					valueField,
				},
			},
		},
	}

	return autil.WrapWidgetWithID(
		widget.T("Add field"),
		widget.T("Add"),
		form,
		wrapper,
		widget.DialogLayoutStable,
		qq.popoverID(),
		qq.formID(),
	)
}

func (qq *AddFilePropertyValueDialog) popoverID() string {
	return "addFilePropertyValuePopover"
}

func (qq *AddFilePropertyValueDialog) formID() string {
	return "addFilePropertyValueForm"
}
