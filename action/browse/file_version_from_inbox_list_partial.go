package browse

import (
	"net/http"

	"entgo.io/ent/dialect/sql"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entquery"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
	"github.com/simpledms/simpledms/util/sqlutil"
)

type FileVersionFromInboxListPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewFileVersionFromInboxListPartial(infra *common.Infra, actions *Actions) *FileVersionFromInboxListPartial {
	config := actionx.NewConfig(actions.Route("file-version-from-inbox-list-partial"), true)
	return &FileVersionFromInboxListPartial{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *FileVersionFromInboxListPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[FileVersionFromInboxDialogData](rw, req, ctx)
	if err != nil {
		return err
	}

	files, err := qq.listFiles(ctx, data)
	if err != nil {
		return err
	}

	return qq.infra.Renderer().Render(
		rw,
		ctx,
		qq.listWrapper(ctx, data, files),
	)
}

func (qq *FileVersionFromInboxListPartial) listFiles(ctx ctxx.Context, data *FileVersionFromInboxDialogData) ([]*enttenant.File, error) {
	if data.TargetFileID == "" {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Target file is required.")
	}

	searchQuery := sqlutil.FTSSafeAndQuery(data.SearchQuery, 300)
	query := ctx.TenantCtx().TTx.File.Query().
		Where(
			file.SpaceID(ctx.SpaceCtx().Space.ID),
			file.DeletedAtIsNil(),
		)
	if searchQuery != "" {
		query = query.Where(file.IsInInbox(true), file.IsDirectory(false))
	} else {
		query = query.Where(entquery.FileIsInInbox(true), entquery.FileIsDirectory(false))
	}

	if searchQuery != "" {
		query = query.Where(func(qs *sql.Selector) {
			entquery.ApplyFileSearchCandidateFilterWithDirectory(
				qs,
				searchQuery,
				ctx.SpaceCtx().Space.ID,
				true,
				false,
			)
		})
		query = query.Limit(51)
	} else {
		query = query.Order(entquery.OrderFileName, file.ByID())
	}

	return query.All(ctx)
}

func (qq *FileVersionFromInboxListPartial) findInboxFile(ctx ctxx.Context, sourceFileID string) (*enttenant.File, error) {
	if sourceFileID == "" {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "Source file is required.")
	}

	filex, err := qq.infra.FileRepo.Get(ctx, sourceFileID)
	if err != nil {
		return nil, err
	}
	if !filex.Data.IsInInbox {
		return nil, e.NewHTTPErrorf(http.StatusBadRequest, "File must be in the Inbox.")
	}

	return filex.Data, nil
}

func (qq *FileVersionFromInboxListPartial) listWrapper(ctx ctxx.Context, data *FileVersionFromInboxDialogData, files []*enttenant.File) *widget.Container {
	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: qq.actions.FileVersionFromInboxDialog.listID(),
		},
		Child: &widget.List{Children: qq.listItems(ctx, data, files)},
	}
}

func (qq *FileVersionFromInboxListPartial) listItems(ctx ctxx.Context, data *FileVersionFromInboxDialogData, files []*enttenant.File) []widget.IWidget {
	if len(files) == 0 {
		headline := widget.T("No matches found.")
		if data.SearchQuery == "" {
			headline = widget.T("The Inbox is empty.")
		}
		return []widget.IWidget{
			&widget.ListItem{
				Headline: headline,
				Type:     widget.ListItemTypeHelper,
			},
		}
	}

	items := make([]widget.IWidget, 0, len(files))
	for _, filex := range files {
		listItem := &widget.ListItem{
			Headline:       widget.Tu(filex.Name),
			IsSelected:     filex.PublicID.String() == data.SourceFileID,
			RadioGroupName: "SourceFileID",
			RadioValue:     filex.PublicID.String(),
		}
		items = append(items, listItem)
	}

	return items
}
