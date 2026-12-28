package browse

import (
	"log"

	acommon "github.com/simpledms/simpledms/action/common"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/filepropertyassignment"
	"github.com/simpledms/simpledms/db/enttenant/property"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type FilePropertiesPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewFilePropertiesPartial(infra *common.Infra, actions *Actions) *FilePropertiesPartial {
	config := actionx.NewConfig(
		actions.Route("file-properties-partial"),
		true,
	)
	return &FilePropertiesPartial{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *FilePropertiesPartial) Data(fileID string) *FilePropertiesPartialData {
	return &FilePropertiesPartialData{
		FileID: fileID,
	}
}

func (qq *FilePropertiesPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[FilePropertiesPartialData](rw, req, ctx)
	if err != nil {
		return err
	}

	view, err := qq.Widget(ctx, data)
	if err != nil {
		return err
	}
	return qq.infra.Renderer().Render(rw, ctx, view)
}

func (qq *FilePropertiesPartial) Widget(
	ctx ctxx.Context,
	data *FilePropertiesPartialData,
) (*widget.ScrollableContent, error) {
	filex, err := qq.infra.FileRepo.GetWithDeleted(ctx, data.FileID)
	if err != nil {
		return nil, err
	}

	assignments := ctx.SpaceCtx().TTx.FilePropertyAssignment.Query().
		Where(filepropertyassignment.FileID(filex.Data.ID)).
		WithProperty(
			func(query *enttenant.PropertyQuery) {
				query.Order(property.ByName())
			},
		).
		AllX(ctx)

	if !filex.Data.DeletedAt.IsZero() {
		return qq.readOnlyWidget(ctx, assignments), nil
	}

	addFieldButton := &widget.Button{
		Label:     widget.T("Add field"),
		Icon:      widget.NewIcon("add"),
		StyleType: widget.ButtonStyleTypeOutlined,
		HTMXAttrs: qq.actions.AddFilePropertyCmd.ModalLinkAttrs(
			qq.actions.AddFilePropertyCmd.Data(filex.Data.PublicID.String()),
			"",
		),
	}

	var children []widget.IWidget
	if len(assignments) == 0 {
		children = append(children, &widget.EmptyState{
			Headline: widget.T("No fields assigned yet."),
			Actions: []widget.IWidget{
				addFieldButton,
			},
		})
	} else {
		children = append(children, addFieldButton)
		for _, assignment := range assignments {
			if assignment.Edges.Property == nil {
				continue
			}
			children = append(children, qq.propertyAssignmentBlock(ctx, filex, assignment))
		}
	}

	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.ID(),
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxTrigger: event.HxTrigger(
				event.FilePropertyUpdated,
				event.PropertyCreated,
				event.PropertyUpdated,
				event.PropertyDeleted,
			),
			HxPost:   qq.Endpoint(),
			HxVals:   util.JSON(data),
			HxTarget: "#" + qq.ID(),
			HxSwap:   "outerHTML",
		},
		GapY:     true,
		Children: children,
		MarginY:  true,
	}, nil
}

// readOnlyWidget shows the fields of a file in Trash.
func (qq *FilePropertiesPartial) readOnlyWidget(
	ctx ctxx.Context,
	assignments []*enttenant.FilePropertyAssignment,
) *widget.ScrollableContent {
	var children widget.IWidget = &widget.EmptyState{
		Headline: widget.T("No fields assigned yet."),
	}
	if len(assignments) > 0 {
		var items []*widget.ListItem
		for _, assignment := range assignments {
			if assignment.Edges.Property == nil {
				continue
			}
			items = append(items, &widget.ListItem{
				Headline:       widget.Tu(autil.PropertyLabel(assignment.Edges.Property)),
				SupportingText: widget.Tu(acommon.FilePropertyValueText(ctx, assignment)),
			})
		}
		children = &widget.List{Children: items}
	}
	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.ID(),
		},
		GapY:     true,
		Children: children,
		MarginY:  true,
	}
}

func (qq *FilePropertiesPartial) ID() string {
	return "fileProperties"
}

func (qq *FilePropertiesPartial) propertyAssignmentBlock(
	ctx ctxx.Context,
	filex *filemodel.File,
	assignment *enttenant.FilePropertyAssignment,
) *widget.Column {
	propertyx := assignment.Edges.Property
	if propertyx == nil {
		return &widget.Column{}
	}

	htmxAttrsFn := func(hxTrigger string) widget.HTMXAttrs {
		return widget.HTMXAttrs{
			HxTrigger: hxTrigger,
			HxPost:    qq.actions.SetFilePropertyCmd.Endpoint(),
			HxSwap:    "none",
			HxVals:    util.JSON(qq.actions.SetFilePropertyCmd.Data(filex.Data.PublicID.String(), propertyx.ID)),
			HxInclude: "this",
		}
	}

	field, found := fieldByProperty(propertyx, assignment, htmxAttrsFn)
	if !found {
		log.Println("unknown property type: ", propertyx.Type)
		return &widget.Column{}
	}

	removeButton := &widget.Row{
		JustifyEnd: true,
		Children: &widget.Link{
			Child: widget.T("Remove").SetWrap().SetSmall(),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:    qq.actions.RemoveFilePropertyCmd.Endpoint(),
				HxVals:    util.JSON(qq.actions.RemoveFilePropertyCmd.Data(filex.Data.PublicID.String(), propertyx.ID)),
				HxSwap:    "none",
				HxConfirm: widget.Tf("Remove «%s» and its value from this file?", propertyx.Name).String(ctx),
			},
		},
	}

	return &widget.Column{
		GapYSize:         widget.Gap2,
		NoOverflowHidden: true,
		AutoHeight:       true,
		Children: []widget.IWidget{
			field,
			removeButton,
		},
	}
}
