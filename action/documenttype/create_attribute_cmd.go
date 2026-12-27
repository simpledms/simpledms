package documenttype

// package action

import (
	"fmt"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/attribute"
	"github.com/simpledms/simpledms/db/enttenant/tag"
	documenttypemodel "github.com/simpledms/simpledms/model/tenant/documenttype"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

// TODO rename to Add or CreateTagAttribute
type CreateAttributeCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
	*autil.FormHelper[CreateAttributeCmdData]
}

func NewCreateAttributeCmd(infra *common.Infra, actions *Actions) *CreateAttributeCmd {
	config := actionx.NewConfig(
		actions.Route("create-attribute-cmd"),
		false,
	)
	formHelper := autil.NewFormHelperX[CreateAttributeCmdData](
		infra,
		config,
		widget.T("Add tag group attribute"),
		widget.T("Add"),
	)
	return &CreateAttributeCmd{
		infra:      infra,
		actions:    actions,
		Config:     config,
		FormHelper: formHelper,
	}
}

func (qq *CreateAttributeCmd) Data(documentTypeID int64) *CreateAttributeCmdData {
	return &CreateAttributeCmdData{
		DocumentTypeID: documentTypeID,
	}
}

func (qq *CreateAttributeCmd) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	data, err := autil.FormData[CreateAttributeCmdFormData](rw, req, ctx)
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

	attributex, err := documentTypex.CreateTagAttribute(ctx, data.Name, data.TagID, data.IsNameGiving)
	if err != nil {
		return err
	}

	rw.Header().Set("HX-Reswap", "none")
	rw.Header().Set("HX-Trigger", event.DocumentTypeAttributeCreated.String())

	return qq.infra.Renderer().Render(
		rw,
		ctx,
		widget.NewSnackbarf("Attribute «%s» created.", attributex.Name),
	)
}

func (qq *CreateAttributeCmd) FormHandler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	data, err := autil.FormDataX[CreateAttributeCmdFormData](rw, req, ctx, true)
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

func (qq *CreateAttributeCmd) Form(
	ctx ctxx.Context,
	data *CreateAttributeCmdFormData,
	wrapper actionx.ResponseWrapper,
	hxTarget string,
) renderable.Renderable {
	addedTagIDs := ctx.SpaceCtx().TTx.Attribute.Query().
		Where(
			attribute.SpaceID(ctx.SpaceCtx().Space.ID),
			attribute.DocumentTypeID(data.DocumentTypeID),
		).
		QueryTag().
		IDsX(ctx)
	tagGroups := ctx.SpaceCtx().Space.QueryTags().
		Where(tag.TypeEQ(tagtype.Group), tag.IDNotIn(addedTagIDs...)).
		Order(tag.ByName()).
		AllX(ctx)
	if len(tagGroups) == 0 {
		return autil.WrapWidgetWithID(
			widget.T("Add tag group attribute"),
			nil,
			&widget.EmptyState{
				Headline: widget.T("No unassigned tag groups available."),
				Actions: []widget.IWidget{
					&widget.Button{
						Label: widget.T("Manage tags"),
						Icon:  widget.NewIcon("label"),
						HTMXAttrs: widget.HTMXAttrs{
							HxGet: route.ManageTags(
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
					qq.tagsList(tagGroups),
				},
			},
		},
	}

	return autil.WrapWidgetWithID(
		widget.T("Add tag group attribute"),
		widget.T("Add"),
		form,
		wrapper,
		widget.DialogLayoutStable,
		qq.popoverID(),
		qq.formID(),
	)

}

func (qq *CreateAttributeCmd) popoverID() string {
	return "createAttributePopover"
}

func (qq *CreateAttributeCmd) formID() string {
	return "createAttributeForm"
}

func (qq *CreateAttributeCmd) tagsList(tagGroups []*enttenant.Tag) widget.IWidget {
	// TODO implement pagination
	// TODO add value tags
	var items []*widget.ListItem
	for _, tagGroup := range tagGroups {
		icon := "label"
		if tagGroup.Icon != "" {
			icon = tagGroup.Icon
		}
		items = append(items, &widget.ListItem{
			RadioGroupName: "TagID",
			RadioValue:     fmt.Sprintf("%d", tagGroup.ID),
			Headline:       widget.Tu(tagGroup.Name),
			Leading:        widget.NewIcon(icon),
		})
	}

	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.tagsListID(),
		},
		Children: &widget.List{
			Children: items,
		},
	}
}

func (qq *CreateAttributeCmd) tagsListID() string {
	return "tagsList"
}
