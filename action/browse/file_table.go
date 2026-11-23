package browse

import (
	"fmt"
	"os"
	"strings"

	acommon "github.com/simpledms/simpledms/action/common"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/filelistpreference"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	"github.com/simpledms/simpledms/ui/uix/route"
)

func (qq *ListDirPartial) fileTable(
	ctx ctxx.Context,
	state *ListDirPartialState,
	data *ListDirPartialData,
	offset int,
	queryResult *ListDirFileQueryResult,
	preferences *filelistpreference.FileListPreferences,
) *widget.Table {
	tableColumns := acommon.NewFileTableColumns(ctx, queryResult.Children, preferences)

	columns := tableColumns.Columns()
	rows := make([]*widget.TableRow, 0, len(queryResult.Children))
	for _, child := range queryResult.Children {
		rows = append(rows, qq.fileTableRow(
			ctx,
			state,
			data,
			child,
			queryResult.ChildParentFullPaths,
			tableColumns,
		))
	}
	if queryResult.HasMore {
		rows = append(rows, qq.fileTableLoadMoreRow(offset, len(columns)))
	}

	return &widget.Table{
		Columns: columns,
		Rows:    rows,
	}
}

func (qq *ListDirPartial) fileTableLoadMoreRow(offset int, columnCount int) *widget.TableRow {
	cells := make([]*widget.TableCell, 0, columnCount)
	for qi := 0; qi < columnCount; qi++ {
		child := widget.Tu("")
		if qi == 0 {
			child = widget.T("Loading more…")
		}
		cells = append(cells, &widget.TableCell{Child: child})
	}
	return &widget.TableRow{
		Widget: widget.Widget[widget.TableRow]{
			ID: "listDirLoadMoreTable",
		},
		Cells: cells,
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:    qq.Endpoint() + "?offset=" + fmt.Sprintf("%d", offset+qq.pageSize()),
			HxTrigger: "intersect once",
			HxTarget:  "#listDirLoadMoreTable",
			HxSwap:    "outerHTML",
		},
	}
}

func (qq *ListDirPartial) fileTableRow(
	ctx ctxx.Context,
	state *ListDirPartialState,
	data *ListDirPartialData,
	filex *enttenant.File,
	childParentFullPaths map[int64]string,
	tableColumns *acommon.FileTableColumns,
) *widget.TableRow {
	cells := tableColumns.Cells(ctx, filex, func() widget.IWidget {
		return qq.fileTableNameCell(ctx, state, data, filex, childParentFullPaths)
	})

	return &widget.TableRow{
		HTMXAttrs:    qq.fileTableRowHTMXAttrs(ctx, data.CurrentDirID, filex),
		Cells:        cells,
		ContextMenu:  qq.actions.FileContextMenuPartial.LazyMenu(filex),
		IsSelected:   filex.PublicID.String() == data.SelectedFileID,
		IsSelectable: !filex.IsDirectory,
	}
}

func (qq *ListDirPartial) fileTableNameCell(
	ctx ctxx.Context,
	state *ListDirPartialState,
	data *ListDirPartialData,
	filex *enttenant.File,
	childParentFullPaths map[int64]string,
) widget.IWidget {
	namePrefix := ""
	withDocumentType := false
	if state.IsRecursive && ctx.SpaceCtx().Space.IsFolderMode {
		parentFullPath := childParentFullPaths[filex.ParentID]
		currentDirPath := qq.infra.FileSystem().FileTree().FullPathByPublicIDX(ctx, data.CurrentDirID)
		parentFullPath = strings.TrimPrefix(parentFullPath, currentDirPath+string(os.PathSeparator))
		if parentFullPath != "" {
			namePrefix = parentFullPath + " » "
			withDocumentType = true
		}
	}

	name := filex.Name
	if !filex.IsDirectory {
		name = filemodel.NewFile(filex).FilenameInApp(ctx, withDocumentType)
	}
	name = namePrefix + name

	icon := widget.NewIcon("description")
	if filex.IsDirectory {
		icon = widget.NewIcon("folder")
	}
	if filex.IsRootDir {
		icon = widget.NewIcon("home")
	}

	return &widget.Row{
		Children: []widget.IWidget{
			icon,
			widget.Tu(name),
		},
	}
}

func (qq *ListDirPartial) fileTableRowHTMXAttrs(
	ctx ctxx.Context,
	currentDirID string,
	filex *enttenant.File,
) widget.HTMXAttrs {
	if filex.IsDirectory {
		return widget.HTMXAttrs{
			HxGet:     route.Browse(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, filex.PublicID.String()),
			HxHeaders: autil.PreserveStateHeader(),
			HxSwap: fmt.Sprintf(
				"innerHTML show:#%s>div>.js-list>.js-list-item:first-child:bottom",
				qq.FileListID(),
			),
		}
	}

	return widget.HTMXAttrs{
		HxTarget: "#details",
		HxSwap:   "outerHTML",
		HxGet: route.BrowseFile(
			ctx.TenantCtx().TenantID,
			ctx.SpaceCtx().SpaceID,
			currentDirID,
			filex.PublicID.String(),
		),
		HxHeaders: autil.PreserveStateHeader(),
	}
}
