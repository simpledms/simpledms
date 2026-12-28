package trash

import (
	"net/http"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/schema"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	trashmodel "github.com/simpledms/simpledms/model/tenant/trash"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type TrashWithSelectionPage struct {
	infra   *common.Infra
	actions *Actions
}

func NewTrashWithSelectionPage(infra *common.Infra, actions *Actions) *TrashWithSelectionPage {
	return &TrashWithSelectionPage{
		infra:   infra,
		actions: actions,
	}
}

func (qq *TrashWithSelectionPage) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	fileIDStr := req.PathValue("file_id")
	if fileIDStr == "" {
		return e.NewHTTPErrorf(http.StatusBadRequest, "No file ID provided.")
	}

	filex, err := qq.infra.FileRepo.GetWithDeleted(ctx, fileIDStr)
	if err != nil {
		return err
	}
	if filex.Data.IsDirectory {
		return e.NewHTTPErrorf(http.StatusBadRequest, "File preview is not available for folders.")
	}

	state := autil.StateX[FileTabsPartialState](rw, req)
	// commented on 28.01.2026
	// rw.Header().Set("HX-Push-Url", route.TrashFileWithState(state)(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, filex.Data.PublicID.String()))

	viewx, err := qq.widget(req, ctx, state, filex)
	if err != nil {
		return err
	}
	qq.render(rw, req, ctx, viewx)
	return nil
}

func (qq *TrashWithSelectionPage) render(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	viewx renderable.Renderable,
) {
	if req.Header.Get("HX-Request") == "" {
		viewx = partial.NewBase(widget.T("Trash"), viewx)
	}

	qq.infra.Renderer().RenderX(rw, ctx, viewx)
}

func (qq *TrashWithSelectionPage) widget(
	req *httpx.Request,
	ctx ctxx.Context,
	state *FileTabsPartialState,
	filex *filemodel.File,
) (renderable.Renderable, error) {
	filePreview, err := qq.filePreview(ctx, state, filex)
	if err != nil {
		return nil, err
	}
	if req.Header.Get("HX-Target") == "details" {
		return filePreview, nil
	}

	listDetailLayout := &widget.ListDetailLayout{
		Widget: widget.Widget[widget.ListDetailLayout]{ID: "trashLayout"},
		AppBar: qq.actions.TrashRootPage.appBar(ctx),
		List:   qq.actions.TrashListPartial.Widget(ctx, qq.actions.TrashListPartial.Data(filex.Data.PublicID.String())),
		Detail: filePreview,
	}

	mainLayout := &widget.MainLayout{
		Navigation: partial.NewNavigationRail(ctx, qq.infra, "trash", nil),
		Content:    listDetailLayout,
	}
	return mainLayout, nil
}

func (qq *TrashWithSelectionPage) filePreview(
	ctx ctxx.Context,
	state *FileTabsPartialState,
	filex *filemodel.File,
) (*widget.DetailsWithSheet, error) {
	title := widget.Tu(filex.Data.Name)

	fileDetailsSideSheet, err := qq.actions.FileDetailsSideSheetPartial.Widget(
		ctx,
		qq.actions.FileDetailsSideSheetPartial.Data(filex.Data.PublicID.String()),
		state,
	)
	if err != nil {
		return nil, err
	}
	currentVersion, err := filex.CurrentVersion(schema.SkipSoftDelete(ctx))
	if err != nil {
		return nil, err
	}

	return &widget.DetailsWithSheet{
		AppBar: qq.previewAppBar(ctx, title, filex),
		Child: &widget.Column{
			Children: []widget.IWidget{
				&widget.FilePreview{
					FileURL:  route.TrashDownloadInline(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, filex.Data.PublicID.String()),
					Filename: filex.Filename(ctx),
					MimeType: currentVersion.Data.MimeType,
				},
			},
		},
		SideSheet: fileDetailsSideSheet,
	}, nil
}

func (qq *TrashWithSelectionPage) previewAppBar(ctx ctxx.Context, title *widget.Text, filex *filemodel.File) *widget.AppBar {
	appBar := &widget.AppBar{
		Leading: &widget.IconButton{
			Icon:    "close",
			Tooltip: widget.T("Close preview"),
			HTMXAttrs: widget.HTMXAttrs{
				HxGet:     route.TrashRoot(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID),
				HxOn:      event.DetailsClosed.HxOn("click"),
				HxHeaders: autil.CloseDetailsHeader(),
			},
		},
		Title: &widget.AppBarTitle{
			Text: title,
		},
		Actions: []widget.IWidget{
			&widget.IconButton{
				Icon:    "description",
				Tooltip: widget.T("Show details"),
				HTMXAttrs: widget.HTMXAttrs{
					DialogID: qq.actions.FileDetailsSideSheetPartial.ID(),
				},
			},
			&widget.IconButton{
				Icon:    "restore_from_trash",
				Tooltip: widget.T("Restore"),
				HTMXAttrs: widget.HTMXAttrs{
					HxPost: qq.actions.RestoreFileCmd.Endpoint(),
					HxSwap: "none",
					HxVals: util.JSON(qq.actions.RestoreFileCmd.DataWithOptions(filex.Data.PublicID.String())),
				},
			},
			&widget.Link{
				Href:      route.TrashDownload(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, filex.Data.PublicID.String()),
				IsNoColor: true,
				Filename:  filex.Filename(ctx),
				Child: &widget.IconButton{
					Icon:    "download",
					Tooltip: widget.T("Download"),
				},
			},
		},
	}
	if trashmodel.IsPermanentDeletionAllowed(ctx.TenantCtx().Tenant) {
		appBar.Actions = append(appBar.Actions, &widget.IconButton{
			Icon:      "delete_forever",
			Tooltip:   widget.T("Delete permanently"),
			HTMXAttrs: qq.actions.DeletePermanentlyCmd.HTMXAttrs(ctx, filex.Data),
		})
	}
	return appBar
}
