package inbox

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/simpledms/simpledms/action/browse"
	acommon "github.com/simpledms/simpledms/action/common"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/property"
	"github.com/simpledms/simpledms/db/enttenant/tag"
	"github.com/simpledms/simpledms/model/main/filelistpreference"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

const (
	htmxInputDelay         = "delay:100ms"
	inboxListInputSelector = "#search,#sortBy,#inboxSourceFilter"
	sortByNewestFirst      = acommon.SortByNewestFirst
	sortByOldestFirst      = acommon.SortByOldestFirst
	sortByName             = acommon.SortByName
	sortByRank             = acommon.SortByRank
)

type FilesListPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewListFilesPartial(
	infra *common.Infra,
	actions *Actions,
) *FilesListPartial {
	return &FilesListPartial{
		infra:   infra,
		actions: actions,
		Config: actionx.NewConfig(
			actions.Route("files-list-partial"),
			true,
		),
	}
}

func (qq *FilesListPartial) Data(selectedFileID string) *FilesListPartialData {
	return &FilesListPartialData{
		SelectedFileID: selectedFileID,
	}
}

func (qq *FilesListPartial) WrapperID() string {
	// Keep this distinct from Browse IDs because morph navigation can retain HTMX listeners.
	return "inboxListWrapper"
}

func (qq *FilesListPartial) FileListID() string {
	return "inboxFileList"
}
func (qq *FilesListPartial) Handler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
) error {
	data, err := autil.FormData[FilesListPartialData](rw, req, ctx)
	if err != nil {
		log.Println(err)
		return err
	}

	state, err := qq.actions.InboxPage.prepareState(rw, req, ctx)
	if err != nil {
		return err
	}
	if current, err := url.Parse(req.Header.Get("HX-Current-URL")); err == nil {
		prefix := route.InboxRoot(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID)
		if strings.HasPrefix(current.Path, prefix) {
			data.SelectedFileID = strings.TrimPrefix(current.Path, prefix)
		}
	}
	state.normalizeSortBy()
	if _, err := state.sources(); err != nil {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Invalid source filter.")
	}

	hxTarget := req.URL.Query().Get("hx-target")
	if hxTarget == "#"+qq.FileListID() {
		currentURL := route.InboxRootWithState(state)(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID)
		if data.SelectedFileID != "" {
			currentURL = route.InboxWithState(state)(
				ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, data.SelectedFileID,
			)
		}
		rw.Header().Set("HX-Replace-Url", currentURL)
		fileList := qq.filesList(
			ctx,
			state,
			data,
		)

		return qq.infra.Renderer().Render(
			rw,
			ctx,
			&widget.View{
				Children: []widget.IWidget{
					fileList,
					qq.sortMenuButton(ctx, &state.FilesListPartialState, true),
				},
			},
		)
	}
	if acommon.IsLoadMoreRow(req.Header.Get("Hx-Target"), "inbox") {
		offset, err := offsetFromRequest(req)
		if err != nil {
			log.Println(err)
			return err
		}

		children, hasMore := qq.filesPage(ctx, state, offset)
		return qq.infra.Renderer().Render(
			rw,
			ctx,
			&widget.View{
				Children: qq.filesListItemsFromFiles(ctx, state, data, offset, children, hasMore),
			},
		)
	}
	if acommon.IsLoadMoreRow(req.Header.Get("Hx-Target"), "inboxTable") {
		offset, err := offsetFromRequest(req)
		if err != nil {
			log.Println(err)
			return err
		}

		children, hasMore := qq.filesPage(ctx, state, offset)
		preferences := filelistpreference.NewFileListPreferencesFromValue(ctx.MainCtx().Account.FileListPreferences)
		return qq.infra.Renderer().Render(
			rw,
			ctx,
			&widget.View{
				Children: qq.fileTable(ctx, data, offset, children, hasMore, preferences).Rows,
			},
		)
	}

	return qq.infra.Renderer().Render(rw, ctx, qq.Widget(ctx, state, data.SelectedFileID))
}

func offsetFromRequest(req *httpx.Request) (int, error) {
	offsetStr := req.URL.Query().Get("offset")
	if offsetStr == "" {
		return 0, nil
	}
	return strconv.Atoi(offsetStr)
}

// TODO return error?
// TODO pass in enttenant.File as argument instead of path? how to handle breadcrumbs?
// TODO ListDirData instead of path?
func (qq *FilesListPartial) Widget(
	ctx ctxx.Context,
	state *InboxPageState,
	selectedFileID string,
) *widget.ListDetailLayout {
	state.normalizeSortBy()

	var children []widget.IWidget
	// Keep the same filter controls available while details are selected; refresh
	// requests include their live values and must also work after a direct detail GET.
	appBar := qq.appBar(ctx, state)

	children = append(children,
		qq.filesList(
			ctx,
			state,
			qq.Data(selectedFileID),
		),
	)

	list := &widget.Column{
		Widget: widget.Widget[widget.Column]{
			ID: qq.WrapperID(),
		},
		GapYSize: widget.Gap2,
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:   qq.actions.InboxPage.Endpoint(),
			HxVals:   util.JSON(qq.Data(selectedFileID)), // overrides form fields, must be added via HxInclude
			HxTarget: "#innerContent",                    // not just fileList because of sortBy selection
			HxSwap:   "innerHTML",
			HxTrigger: strings.Join([]string{
				// see comment on HTMXAttrs on ScrollableContent (FileList)
				event.SortByUpdated.HandlerWithModifier(htmxInputDelay), // TODO delay necessary?
				event.SourceFilterChanged.HandlerWithModifier(htmxInputDelay),
				event.FileMoved.Handler(),   // because it also has to close details
				event.FileDeleted.Handler(), // because it also has to close details
				event.InboxChanged.Handler(),
				event.FileVersionMerged.Handler(),
				event.FileListPreferencesUpdated.Handler(),
			}, ", "),
			HxInclude: inboxListInputSelector,
			HxOn: &widget.HxOn{
				Event: "htmx:before-request",
				Handler: "if (event.detail.elt === this && " +
					"!window.location.pathname.includes('/inbox/')) event.preventDefault()",
			},
		},
		Children: children,
	}
	return &widget.ListDetailLayout{
		AppBar: appBar,
		List:   list,
	}
}

func (qq *FilesListPartial) filesList(
	ctx ctxx.Context,
	state *InboxPageState,
	data *FilesListPartialData,
) renderable.Renderable {
	children, hasMore := qq.filesPage(ctx, state, 0)
	preferences := filelistpreference.NewFileListPreferencesFromValue(ctx.MainCtx().Account.FileListPreferences)

	// Build only the rows of the active view; table rows replace list items.
	var content widget.IWidget
	if preferences.IsTable() && len(children) > 0 {
		content = qq.fileTable(ctx, data, 0, children, hasMore, preferences)
	} else {
		content = &widget.List{
			Children: qq.filesListItemsFromFiles(ctx, state, data, 0, children, hasMore),
		}
	}

	if len(children) == 0 && (len(state.SourceValues) > 0 || state.hasActiveSearch()) {
		content = &widget.EmptyState{
			Icon:        widget.NewIcon("search_off"),
			Headline:    widget.T("No matching files."),
			Description: widget.T("Adjust the search or filters."),
		}
	} else if len(children) == 0 {
		content = &widget.EmptyState{
			Icon:     widget.NewIcon("description"),
			Headline: widget.T("No files available yet."),
			// Description: NewText("There are no directories or files available yet, you can create"),
			Actions: []widget.IWidget{
				&widget.Button{
					HTMXAttrs: widget.HTMXAttrs{
						HxPost: qq.actions.Browse.FileUploadDialogPartial.Endpoint(),
						HxVals: util.JSON(qq.actions.Browse.FileUploadDialogPartial.Data(
							ctx.SpaceCtx().SpaceRootDir().PublicID.String(),
							true,
						)),
						LoadInPopover: true,
					},
					Icon:  widget.NewIcon("upload_file"),
					Label: widget.T("Upload file"),
				},
			},
		}
	}

	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.FileListID(),
		},
		Children: content,
		// must be on ScrollableContent and not directly on wx.List because otherwise page breaks
		// if a search has no results and empty state is rendered without HTMXAttrs
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:   qq.EndpointWithParams(actionx.ResponseWrapperNone, "#"+qq.FileListID()),
			HxVals:   util.JSON(data), // overrides form fields, must be added via HxInclude
			HxTarget: "#" + qq.FileListID(),
			HxSwap:   "outerHTML",
			HxSync:   "this:replace",
			HxTrigger: strings.Join([]string{
				// SortByUpdated is handled separately because it has to update sortby
				// context menu and the files list; sortby context menu is part of appbar and thus
				// updating the app bar while using the search input leads to flickering and
				// loss of input while typing
				event.SearchQueryUpdated.HandlerWithModifier(htmxInputDelay),
				event.FileUploaded.Handler(),
				event.ZIPArchiveUnzipped.Handler(), // TODO necessary?
				event.FileUpdated.Handler(),
				event.FilePropertyUpdated.Handler(),
				event.FileDocumentTypeUpdated.Handler(),
				event.TagCreated.Handler(),
				event.TagUpdated.Handler(),
				event.TagDeleted.Handler(),
			}, ", "),
			HxInclude: inboxListInputSelector,
			// Cancel an outgoing island's late notification during a capability transition.
			HxOn: &widget.HxOn{
				Event: "htmx:before-request",
				Handler: "if (event.detail.elt === this && " +
					"!window.location.pathname.includes('/inbox/')) event.preventDefault()",
			},
		},
	}
}

func (qq *FilesListPartial) pageSize() int {
	return 50
}

func (qq *FilesListPartial) filesPage(
	ctx ctxx.Context,
	state *InboxPageState,
	offset int,
) ([]*enttenant.File, bool) {
	children := qq.filesQuery(ctx, state).
		Offset(offset).
		Limit(qq.pageSize() + 1).
		AllX(ctx)
	hasMore := len(children) > qq.pageSize()
	if hasMore {
		children = children[:qq.pageSize()]
	}
	return children, hasMore
}

func (qq *FilesListPartial) filesListItemsFromFiles(
	ctx ctxx.Context,
	state *InboxPageState,
	data *FilesListPartialData,
	offset int,
	children []*enttenant.File,
	hasMore bool,
) []widget.IWidget {
	fileListItems := make([]widget.IWidget, 0, len(children)+1)
	for _, child := range children {
		fileListItems = append(fileListItems, qq.actions.FileListItemPartial.Widget(
			ctx,
			// route.InboxWithState(state),
			route.Inbox,
			child,
			child.PublicID.String() == data.SelectedFileID,
			state.isSortedByDate(),
		))
	}

	if hasMore {
		rowID := acommon.NewLoadMoreRowID("inbox")
		fileListItems = append(fileListItems, &widget.ListItem{
			Widget: widget.Widget[widget.ListItem]{
				ID: rowID,
			},
			Headline: widget.T("Loading more…"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:    qq.Endpoint() + "?offset=" + strconv.Itoa(offset+qq.pageSize()),
				HxVals:    util.JSON(data),
				HxTrigger: "intersect once",
				HxTarget:  "#" + rowID,
				HxSwap:    "outerHTML",
				HxInclude: inboxListInputSelector,
			},
		})
	}

	return fileListItems
}

// LIMIT must be applied by caller
func (qq *FilesListPartial) filesQuery(ctx ctxx.Context, state *InboxPageState) *enttenant.FileQuery {
	state.normalizeSortBy()

	sort := state.SortBy
	if sort != sortByRank && sort != sortByName && sort != sortByOldestFirst {
		sort = sortByNewestFirst // preserve the browser's fallback for stale URL state
	}
	query, err := filemodel.NewInboxQuery().Query(ctx, state.SearchQuery, sort, state.SourceValues)
	if err != nil {
		log.Println(err)
		panic(err) // legacy widget composition relies on Router recovery
	}
	/*Where(func(qs *sql.Selector) {
		// subquery to select all files in search scope
		fileInfoView := sql.Table(fileinfo.Table)
		qs.Where(
			sql.In(
				qs.C(file.FieldID),
				sql.Select(fileInfoView.C(fileinfo.FieldFileID)).
					From(fileInfoView).
					Where(sql.And(
						sqljson.ValueContains(fileInfoView.C(fileinfo.FieldPath), qq.inboxDir.ID),
						sql.NEQ(fileInfoView.C(fileinfo.FieldFileID), qq.inboxDir.ID),
					)),
			),
		)
	})*/

	// searchResultQuery = searchResultQuery.Order(file.ByName())

	return query
}

func (qq *FilesListPartial) appBar(ctx ctxx.Context, state *InboxPageState) *widget.AppBar {
	return &widget.AppBar{
		Leading:          widget.NewIcon("inbox"),
		LeadingAltMobile: partial.NewNavigationRailToggle(),
		Title:            widget.T("Inbox"),
		Actions: []widget.IWidget{
			qq.fileListViewButton(ctx),
			qq.sortMenuButton(ctx, &state.FilesListPartialState, false),
			qq.sourceFilterButton(&state.FilesListPartialState),
		},
		Search: &widget.Search{
			Widget: widget.Widget[widget.Search]{
				ID: "search",
			},
			Name:           "SearchQuery",
			Value:          state.SearchQuery,
			SupportingText: widget.Tf("Search in «Inbox»"),
			HTMXAttrs: widget.HTMXAttrs{
				HxOn: event.SearchQueryUpdated.HxOnWithSearchQueryParamAndRankSortReset("input", "q"),
			},
		},
	}
}

func (qq *FilesListPartial) sortMenuButton(
	ctx ctxx.Context,
	state *FilesListPartialState,
	isOOB bool,
) *widget.Container {
	swapOOB := ""
	if isOOB {
		swapOOB = "outerHTML"
	}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: "inboxSortFilesButton",
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxSwapOOB: swapOOB,
		},
		Child: &widget.IconButton{
			Icon:    "sort",
			Tooltip: widget.T("Sort files"),
			Children: acommon.NewSortListContextMenuWidget().Widget(
				state.SortBy,
				sortByNewestFirst,
				state.hasActiveSearch(),
			),
		},
	}
}

// sourceFilterButton is selected while a source filter is active; the app bar is refreshed
// together with the list on SourceFilterChanged
func (qq *FilesListPartial) sourceFilterButton(state *FilesListPartialState) *widget.IconButton {
	return widget.NewFilterIconButton(qq.actions.SourceFilterDialog.ID(), widget.T("Filter by source"), len(state.SourceValues) > 0, widget.HTMXAttrs{
		Role:          "button",
		HxPost:        qq.actions.SourceFilterDialog.Endpoint(),
		LoadInPopover: true,
	})
}

func (qq *FilesListPartial) fileListViewButton(ctx ctxx.Context) *widget.IconButton {
	preferences := filelistpreference.NewFileListPreferencesFromValue(ctx.MainCtx().Account.FileListPreferences)
	return &widget.IconButton{
		Icon:    "view_agenda",
		Tooltip: widget.T("Change file list view"),
		Children: qq.fileListViewMenu(
			ctx,
			preferences,
		),
	}
}

func (qq *FilesListPartial) fileListViewMenu(
	ctx ctxx.Context,
	preferences *filelistpreference.FileListPreferences,
) *widget.Menu {
	items := []*widget.MenuItem{
		qq.fileListViewMenuItem(widget.T("List"), "list", preferences.ViewMode == filelistpreference.FileListViewModeList),
		qq.fileListViewMenuItem(widget.T("Table"), "table", preferences.ViewMode == filelistpreference.FileListViewModeTable),
	}
	if !preferences.IsTable() {
		return &widget.Menu{
			Widget: widget.Widget[widget.Menu]{
				ID: "inboxFileListViewMenu",
			},
			Position: widget.PositionLeft,
			Items:    items,
		}
	}

	items = append(items, &widget.MenuItem{IsDivider: true})

	for _, column := range []struct {
		column filelistpreference.FileListColumn
		label  *widget.Text
	}{
		{filelistpreference.FileListColumnName, widget.T("Name")},
		{filelistpreference.FileListColumnSource, widget.T("Source")},
		{filelistpreference.FileListColumnOriginalFilename, widget.T("Filename")},
		{filelistpreference.FileListColumnDocumentType, widget.T("Type")},
		{filelistpreference.FileListColumnMetadata, widget.T("Metadata")},
		{filelistpreference.FileListColumnDate, widget.T("Date")},
		{filelistpreference.FileListColumnSize, widget.T("Size")},
	} {
		items = append(items, qq.fileListColumnMenuItem(
			column.label,
			column.column.String(),
			preferences.HasBuiltInColumn(column.column),
		))
	}

	spaceColumns := preferences.SpaceColumnsFor(ctx.SpaceCtx().SpaceID)
	showTags := !spaceColumns.ShowTags
	items = append(items, qq.fileListTagsMenuItem(widget.T("Tags"), showTags, spaceColumns.ShowTags))

	tagGroups := ctx.SpaceCtx().Space.QueryTags().
		Where(tag.TypeEQ(tagtype.Group)).
		Order(tag.ByName()).
		AllX(ctx)
	if len(tagGroups) > 0 {
		items = append(items, &widget.MenuItem{IsDivider: true})
	}
	for _, tagGroup := range tagGroups {
		items = append(items, qq.fileListTagGroupMenuItem(
			widget.Tu(tagGroup.Name),
			tagGroup.ID,
			spaceColumns.HasTagGroupID(tagGroup.ID),
		))
	}

	properties := ctx.SpaceCtx().TTx.Property.Query().Order(property.ByName()).AllX(ctx)
	if len(properties) > 0 {
		items = append(items, &widget.MenuItem{IsDivider: true})
	}
	for _, propertyx := range properties {
		items = append(items, qq.fileListPropertyMenuItem(
			widget.Tu(propertyx.Name),
			propertyx.ID,
			spaceColumns.HasPropertyID(propertyx.ID),
		))
	}

	return &widget.Menu{
		Widget: widget.Widget[widget.Menu]{
			ID: "inboxFileListViewMenu",
		},
		Position: widget.PositionLeft,
		Items:    items,
	}
}

func (qq *FilesListPartial) fileListViewMenuItem(
	label *widget.Text,
	viewMode string,
	isSelected bool,
) *widget.MenuItem {
	data := qq.actions.Browse.UpdateFileListPreferencesCmd.Data()
	data.ViewMode = viewMode
	return &widget.MenuItem{
		Label:          label,
		RadioGroupName: "FileListViewMode",
		RadioValue:     viewMode,
		IsSelected:     isSelected,
		HTMXAttrs:      qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *FilesListPartial) fileListColumnMenuItem(
	label *widget.Text,
	column string,
	isChecked bool,
) *widget.MenuItem {
	data := qq.actions.Browse.UpdateFileListPreferencesCmd.Data()
	data.BuiltInColumn = column
	return &widget.MenuItem{
		Label:         label,
		CheckboxName:  "FileListColumn",
		CheckboxValue: column,
		IsChecked:     isChecked,
		HTMXAttrs:     qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *FilesListPartial) fileListTagsMenuItem(
	label *widget.Text,
	showTags bool,
	isChecked bool,
) *widget.MenuItem {
	data := qq.actions.Browse.UpdateFileListPreferencesCmd.Data()
	data.ShowTags = &showTags
	return &widget.MenuItem{
		Label:         label,
		CheckboxName:  "FileListTags",
		CheckboxValue: "tags",
		IsChecked:     isChecked,
		HTMXAttrs:     qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *FilesListPartial) fileListPropertyMenuItem(
	label *widget.Text,
	propertyID int64,
	isChecked bool,
) *widget.MenuItem {
	data := qq.actions.Browse.UpdateFileListPreferencesCmd.Data()
	data.PropertyID = propertyID
	return &widget.MenuItem{
		Label:         label,
		CheckboxName:  "FileListProperty",
		CheckboxValue: strconv.FormatInt(propertyID, 10),
		IsChecked:     isChecked,
		HTMXAttrs:     qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *FilesListPartial) fileListTagGroupMenuItem(
	label *widget.Text,
	tagGroupID int64,
	isChecked bool,
) *widget.MenuItem {
	data := qq.actions.Browse.UpdateFileListPreferencesCmd.Data()
	data.TagGroupID = tagGroupID
	return &widget.MenuItem{
		Label:         label,
		CheckboxName:  "FileListTagGroup",
		CheckboxValue: strconv.FormatInt(tagGroupID, 10),
		IsChecked:     isChecked,
		HTMXAttrs:     qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *FilesListPartial) fileListPreferencesMenuItemAttrs(
	data *browse.UpdateFileListPreferencesCmdData,
) widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxPost: qq.actions.Browse.UpdateFileListPreferencesCmd.Endpoint(),
		HxVals: util.JSON(data),
		HxSwap: "none",
	}
}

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
	rowID := acommon.NewLoadMoreRowID("inboxTable")
	return &widget.TableRow{
		Widget: widget.Widget[widget.TableRow]{
			ID: rowID,
		},
		Cells: cells,
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:    qq.Endpoint() + "?offset=" + fmt.Sprintf("%d", offset+qq.pageSize()),
			HxVals:    util.JSON(data),
			HxTrigger: "intersect once",
			HxTarget:  "#" + rowID,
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
	cells := tableColumns.Cells(ctx, filex, func() *widget.TableCell {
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

func (qq *FilesListPartial) fileTableNameCell(filex *enttenant.File) *widget.TableCell {
	return &widget.TableCell{
		Leading: widget.NewIcon("description"),
		Child:   widget.Tu(filex.Name),
	}
}

func (qq *FilesListPartial) fileTableRowHTMXAttrs(ctx ctxx.Context, filex *enttenant.File) widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxTarget: "#details",
		HxSwap:   "outerHTML",
		HxSync:   "#details:replace", // the last click wins
		HxGet: route.Inbox(
			ctx.TenantCtx().TenantID,
			ctx.SpaceCtx().SpaceID,
			filex.PublicID.String(),
		),
		HxHeaders: autil.PreserveStateHeader(),
	}
}
