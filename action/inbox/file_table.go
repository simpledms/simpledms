package inbox

import (
	"fmt"

	acommon "github.com/simpledms/simpledms/action/common"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/filelistpreference"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
)

func (qq *FilesListPartial) fileTable(
	ctx ctxx.Context,
	data *FilesListPartialData,
	offset int,
	files []*enttenant.File,
	hasMore bool,
	preferences *filelistpreference.FileListPreferences,
) *widget.Table {
	tableColumns := acommon.NewFileTableColumns(ctx, files, preferences)

	columns := tableColumns.Columns()
	rows := make([]*widget.TableRow, 0, len(files))
	for _, filex := range files {
		rows = append(rows, qq.fileTableRow(ctx, data, filex, tableColumns))
	}
	if hasMore {
		rows = append(rows, qq.fileTableLoadMoreRow(data, offset, len(columns)))
	}

	return &widget.Table{
		Columns: columns,
		Rows:    rows,
	}
}

func (qq *FilesListPartial) fileTableLoadMoreRow(
	data *FilesListPartialData,
	offset int,
	columnCount int,
) *widget.TableRow {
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
			ID: "inboxLoadMoreTable",
		},
		Cells: cells,
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:    qq.Endpoint() + "?offset=" + fmt.Sprintf("%d", offset+qq.pageSize()),
			HxVals:    util.JSON(data),
			HxTrigger: "intersect once",
			HxTarget:  "#inboxLoadMoreTable",
			HxSwap:    "outerHTML",
			HxInclude: "#search,#sortBy",
		},
	}
}

func (qq *FilesListPartial) fileTableRow(
	ctx ctxx.Context,
	data *FilesListPartialData,
	filex *enttenant.File,
	tableColumns *acommon.FileTableColumns,
) *widget.TableRow {
	cells := tableColumns.Cells(ctx, filex, func() widget.IWidget {
		return qq.fileTableNameCell(filex)
	})

	return &widget.TableRow{
		HTMXAttrs:    qq.fileTableRowHTMXAttrs(ctx, filex),
		Cells:        cells,
		ContextMenu:  qq.actions.FileContextMenuPartial.LazyMenu(filex),
		IsSelected:   filex.PublicID.String() == data.SelectedFileID,
		IsSelectable: true,
	}
}

func (qq *FilesListPartial) fileTableNameCell(filex *enttenant.File) widget.IWidget {
	return &widget.Row{
		Children: []widget.IWidget{
			widget.NewIcon("description"),
			widget.Tu(filex.Name),
		},
	}
}

func (qq *FilesListPartial) fileTableRowHTMXAttrs(ctx ctxx.Context, filex *enttenant.File) widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxTarget: "#details",
		HxSwap:   "outerHTML",
		HxGet: route.Inbox(
			ctx.TenantCtx().TenantID,
			ctx.SpaceCtx().SpaceID,
			filex.PublicID.String(),
		),
		HxHeaders: autil.PreserveStateHeader(),
	}
}
