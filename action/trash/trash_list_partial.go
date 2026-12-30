package trash

import (
	"net/url"
	"strings"

	"entgo.io/ent/dialect/sql"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	"github.com/simpledms/simpledms/db/entx"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	usermodel "github.com/simpledms/simpledms/model/tenant/user"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
	"github.com/simpledms/simpledms/util/timex"
)

type TrashListPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewTrashListPartial(infra *common.Infra, actions *Actions) *TrashListPartial {
	return &TrashListPartial{
		infra:   infra,
		actions: actions,
		Config: actionx.NewConfig(
			actions.Route("trash-list-partial"),
			true,
		),
	}
}

func (qq *TrashListPartial) Data(selectedFileID string) *TrashListPartialData {
	return &TrashListPartialData{SelectedFileID: selectedFileID}
}

func (qq *TrashListPartial) ListID() string {
	return "trashList"
}

func (qq *TrashListPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[TrashListPartialData](rw, req, ctx)
	if err != nil {
		return err
	}

	if current, err := url.Parse(req.Header.Get("HX-Current-URL")); err == nil {
		prefix := route.TrashRoot(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID)
		if strings.HasPrefix(current.Path, prefix) {
			data.SelectedFileID = strings.TrimPrefix(current.Path, prefix)
		}
	}
	var detail *widget.DetailsWithSheet
	if data.SelectedFileID != "" {
		filex, err := ctx.SpaceCtx().Space.QueryFiles().Where(
			file.PublicID(entx.NewCIText(data.SelectedFileID)), file.DeletedAtNotNil(),
		).Only(schema.SkipSoftDelete(ctx))
		if enttenant.IsNotFound(err) {
			data.SelectedFileID = ""
			rw.Header().Set("HX-Replace-Url", route.TrashRoot(
				ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID,
			))
		} else if err != nil {
			return err
		} else {
			detail, err = qq.actions.TrashWithSelectionPage.filePreview(ctx,
				autil.StateX[FileTabsPartialState](rw, req), filemodel.NewFile(filex))
			if err != nil {
				return err
			}
		}
	}
	return qq.infra.Renderer().Render(rw, ctx, &widget.ListDetailLayout{
		Widget: widget.Widget[widget.ListDetailLayout]{ID: "trashLayout"},
		AppBar: qq.actions.TrashRootPage.appBar(ctx),
		List:   qq.Widget(ctx, data),
		Detail: detail,
	})
}

func (qq *TrashListPartial) Widget(ctx ctxx.Context, data *TrashListPartialData) renderable.Renderable {
	deletedFiles := qq.filesQuery(ctx).
		WithDeleter().
		Order(file.ByDeletedAt(sql.OrderDesc())).
		AllX(schema.SkipSoftDelete(ctx))

	var listItems []widget.IWidget
	for _, filex := range deletedFiles {
		isSelected := data != nil && filex.PublicID.String() == data.SelectedFileID
		listItems = append(listItems, qq.listItem(ctx, filex, isSelected))
	}

	var content widget.IWidget
	content = &widget.List{
		Children: listItems,
	}

	if len(listItems) == 0 {
		content = &widget.EmptyState{
			Icon:     widget.NewIcon("delete"),
			Headline: widget.T("Trash is empty."),
		}
	}

	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.ListID(),
		},
		Children: content,
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.Endpoint(),
			HxTrigger: event.HxTrigger(
				event.FileRestored,
				event.FileDeletedPermanently,
			),
			HxTarget: "#innerContent",
			HxSwap:   "innerHTML",
		},
	}
}

func (qq *TrashListPartial) filesQuery(ctx ctxx.Context) *enttenant.FileQuery {
	return ctx.TenantCtx().TTx.File.Query().
		Where(
			file.SpaceID(ctx.SpaceCtx().Space.ID),
			file.DeletedAtNotNil(),
			file.IsDirectory(false),
		)
}

func (qq *TrashListPartial) listItem(
	ctx ctxx.Context,
	filex *enttenant.File,
	isSelected bool,
) *widget.ListItem {
	return &widget.ListItem{
		RadioGroupName: "trashListRadioGroup",
		RadioValue:     filex.PublicID.String(),
		Leading:        widget.NewIcon("description").SmallPadding(),
		Headline:       widget.Tu(filemodel.NewFile(filex).FilenameInApp(ctx, false)),
		SupportingText: qq.deletedText(ctx, filex),
		IsSelected:     isSelected,
		ContextMenu:    qq.actions.TrashContextMenuWidget.Widget(ctx, filex),
		HTMXAttrs: widget.HTMXAttrs{
			HxTarget: "#details",
			HxSwap:   "outerHTML",
			HxSync:   "#details:replace", // the last click wins
			HxGet: route.TrashFile(
				ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, filex.PublicID.String(),
			),
			HxHeaders: autil.PreserveStateHeader(),
		},
	}
}

func (qq *TrashListPartial) deletedText(ctx ctxx.Context, filex *enttenant.File) *widget.Text {
	deletedAtDate := timex.NewDate(filex.DeletedAt.In(ctx.VisitorCtx().Location))
	deletedAt := deletedAtDate.String(ctx.MainCtx().LanguageBCP47)
	if filex.Edges.Deleter == nil {
		return widget.Tf("Deleted: %s", deletedAt)
	}
	return widget.Tf("Deleted: %s by %s", deletedAt, usermodel.NewUser(filex.Edges.Deleter).Name())
}
