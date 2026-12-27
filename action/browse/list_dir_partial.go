package browse

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	acommon "github.com/simpledms/simpledms/action/common"
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	"github.com/simpledms/simpledms/db/enttenant/property"
	"github.com/simpledms/simpledms/db/enttenant/tag"
	"github.com/simpledms/simpledms/db/entx"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/model/main/filelistpreference"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	propertymodel "github.com/simpledms/simpledms/model/tenant/property"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/partial"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
	"github.com/simpledms/simpledms/util/timex"
)

const (
	sortByNewestFirst = acommon.SortByNewestFirst
	sortByOldestFirst = acommon.SortByOldestFirst
	sortByName        = acommon.SortByName
	sortByRank        = acommon.SortByRank
)

type ListDirPartial struct {
	infra            *common.Infra
	actions          *Actions
	fileQueryService *ListDirFileQueryService
	*actionx.Config
}

func NewListDirPartial(
	infra *common.Infra,
	actions *Actions,
) *ListDirPartial {
	return &ListDirPartial{
		infra:            infra,
		actions:          actions,
		fileQueryService: NewListDirFileQueryService(infra),
		Config: actionx.NewConfig(
			actions.Route("list-dir-partial"),
			true,
		),
	}
}

func (qq *ListDirPartial) Data(currentDirID, selectedFileID string) *ListDirPartialData {
	return &ListDirPartialData{
		CurrentDirID:   currentDirID,
		SelectedFileID: selectedFileID,
	}
}

func (qq *ListDirPartial) WrapperID() string {
	return "listDirWrapper"
}

func (qq *ListDirPartial) FileListID() string {
	return "fileList"
}

func (qq *ListDirPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[ListDirPartialData](rw, req, ctx)
	if err != nil {
		return err
	}

	/*
		// necessary because when filterChip is clicked, the info is send as form
		state, err := autil.FormData[ListDirPartialState](rw, req, ctx)
		if err != nil {
			return err
		}
	*/
	state := autil.StateX[ListDirPartialState](rw, req)
	if req.PostForm.Has("SearchQuery") {
		state.SearchQuery = req.PostForm.Get("SearchQuery")
	}
	// Detail navigation replaces only #details, so the list's original payload may be stale.
	if current, err := url.Parse(req.Header.Get("HX-Current-URL")); err == nil {
		_, data.SelectedFileID, _ = strings.Cut(current.Path, "/file/")
	}

	hxTarget := req.URL.Query().Get("hx-target")
	if hxTarget == "#"+qq.FileListID() {
		// rw.Header().Set("HX-Replace-Url", route.BrowseWithState(state)(data.CurrentDirID))

		// dir := ctx.TenantCtx().TTx.File.GetX(ctx, data.CurrentDirID)
		dir, err := qq.infra.FileRepo.Get(ctx, data.CurrentDirID)
		if err != nil {
			return err
		}
		fileList := qq.filesList(
			ctx,
			state,
			dir,
			data,
			0,
		)

		return qq.infra.Renderer().Render(
			rw,
			ctx,
			&widget.View{
				Children: []widget.IWidget{
					fileList,
					qq.sortMenuButton(ctx, state, true),
				},
			},
		)
	}

	targetID := req.Header.Get("Hx-Target")
	if targetID == qq.filtersButtonID() {
		return qq.infra.Renderer().Render(
			rw,
			ctx,
			qq.filtersButton(ctx, state, data.CurrentDirID),
		)
	}

	if targetID == "listDirLoadMore" {
		// TODO not a good solution, should be more consistent...
		//		both is not good, additional state loading and separate offset
		state = autil.StateX[ListDirPartialState](rw, req)
		offset := 0
		offsetStr := req.URL.Query().Get("offset")
		if offsetStr != "" {
			offset, err = strconv.Atoi(offsetStr)
			if err != nil {
				log.Println(err)
				return err
			}
		}

		dir, err := qq.infra.FileRepo.Get(ctx, data.CurrentDirID)
		if err != nil {
			return err
		}
		return qq.infra.Renderer().Render(
			rw,
			ctx,
			&widget.View{
				Children: qq.filesListItems(
					ctx,
					state,
					qq.Data(dir.Data.PublicID.String(), data.SelectedFileID),
					offset,
				),
			},
		)
	}
	if targetID == "listDirLoadMoreTable" {
		state = autil.StateX[ListDirPartialState](rw, req)
		offset := 0
		offsetStr := req.URL.Query().Get("offset")
		if offsetStr != "" {
			offset, err = strconv.Atoi(offsetStr)
			if err != nil {
				log.Println(err)
				return err
			}
		}

		queryResult := qq.fileQueryService.Query(
			ctx,
			state,
			data,
			offset,
			qq.pageSize(),
			qq.applyPropertyFilter,
		)
		preferences := filelistpreference.NewFileListPreferencesFromValue(ctx.MainCtx().Account.FileListPreferences)
		return qq.infra.Renderer().Render(
			rw,
			ctx,
			&widget.View{
				Children: qq.fileTable(ctx, state, data, offset, queryResult, preferences).Rows,
			},
		)
	}

	var selected *enttenant.File
	if data.SelectedFileID != "" {
		selected, err = ctx.SpaceCtx().Space.QueryFiles().Where(
			file.PublicID(entx.NewCIText(data.SelectedFileID)),
		).Only(ctx)
		if enttenant.IsNotFound(err) {
			data.SelectedFileID = ""
			rw.Header().Set("HX-Replace-Url", route.BrowseWithState(state)(
				ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, data.CurrentDirID,
			))
		} else if err != nil {
			log.Println(err)
			return err
		}
	}
	view := qq.Widget(ctx, state, data.CurrentDirID, data.SelectedFileID)
	if selected != nil {
		currentDir, err := qq.infra.FileRepo.Get(ctx, data.CurrentDirID)
		if err != nil {
			return err
		}
		view.Detail, err = qq.actions.FilePreviewPartial.Widget(
			ctx, autil.StateX[FilePreviewPartialState](rw, req),
			currentDir, filemodel.NewFile(selected),
		)
		if err != nil {
			return err
		}
	}
	return qq.infra.Renderer().Render(rw, ctx, view)
}

func (qq *ListDirPartial) WidgetHandler(
	rw httpx.ResponseWriter,
	req *httpx.Request,
	ctx ctxx.Context,
	fileID string,
	selectedFileID string,
) *widget.ListDetailLayout {
	state := autil.StateX[ListDirPartialState](rw, req)

	return qq.Widget(
		ctx,
		state,
		fileID,
		selectedFileID,
	)
}

// TODO return error?
// TODO pass in enttenant.File as argument instead of path? how to handle breadcrumbs?
// TODO ListDirPartialData instead of path?
func (qq *ListDirPartial) Widget(
	ctx ctxx.Context,
	state *ListDirPartialState,
	fileID string,
	selectedFileID string,
) *widget.ListDetailLayout {
	// dir := ctx.TenantCtx().TTx.File.GetX(ctx, fileID)
	dirWithParentx := ctx.TenantCtx().TTx.File.Query().WithParent().Where(file.PublicID(entx.NewCIText(fileID))).OnlyX(ctx)
	dirWithParent := filemodel.NewFile(dirWithParentx)

	if !dirWithParent.Data.IsDirectory {
		// TODO handle error... return container with error message for user? but should also be 404
		return &widget.ListDetailLayout{}
	}

	var children []widget.IWidget

	children = append(children,
		qq.filesList(
			ctx,
			state,
			dirWithParent,
			qq.Data(dirWithParent.Data.PublicID.String(), selectedFileID),
			0,
		),
	)

	if ctx.SpaceCtx().Space.IsFolderMode {
		var breadcrumbs []widget.IWidget
		if dirWithParent.Data.ID > 0 {
			pathFiles := qq.infra.FileSystem().FileTree().PathFilesByFileIDX(ctx, dirWithParent.Data.ID)
			for qi, pathFile := range pathFiles {
				var breadcrumbLabel widget.IWidget
				var accessibleLabel *widget.Text
				if qi == 0 {
					accessibleLabel = widget.T("Home")
					// TODO home Icon
					breadcrumbLabel = &widget.Icon{
						Name: "home",
						Size: widget.IconSizeSmall,
					}
				} else {
					breadcrumbLabel = widget.Tu(pathFile.Name).SetWrap()
				}
				if qi != len(pathFiles)-1 {
					breadcrumbs = append(breadcrumbs, &widget.Link{
						Href:  route.Browse(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, pathFile.PublicID.String()),
						Child: breadcrumbLabel,
						Label: accessibleLabel,
					})
					breadcrumbs = append(breadcrumbs, widget.T("»")) // TODO use icon instead?
				} else {
					// last elem
					breadcrumbs = append(breadcrumbs, breadcrumbLabel)
				}
			}
		}
		if len(breadcrumbs) > 0 {
			children = append(children, &widget.StatusBar{
				Child: breadcrumbs,
			})
		}
	}

	list := &widget.Column{
		GapYSize: widget.Gap2,
		Children: children,
	}

	return &widget.ListDetailLayout{
		Widget: widget.Widget[widget.ListDetailLayout]{
			ID: qq.WrapperID(),
		},
		AppBar: qq.appBar(ctx, state, dirWithParent),
		// the empty refresh trigger is kept outside of the gapped column; otherwise it takes a
		// gap slot and shifts the content down
		List: []widget.IWidget{
			qq.sortUpdateTrigger(dirWithParent.Data.PublicID.String(), selectedFileID),
			qq.filtersSideSheetTrigger(dirWithParent.Data.PublicID.String()),
			list,
		},
	}
}

// filtersSideSheetTrigger reopens the filters side sheet where side sheets are open by default
// (see DefaultSideSheetTrigger) because the file details side sheet replaced it
func (qq *ListDirPartial) filtersSideSheetTrigger(currentDirID string) *widget.Container {
	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: "browseFiltersSideSheetTrigger",
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:        qq.actions.FiltersDialog.Endpoint(),
			HxVals:        util.JSON(qq.actions.FiltersDialog.Data(currentDirID)),
			LoadInPopover: true,
			HxTrigger: event.DetailsClosed.String() +
				"[window.matchMedia('(min-width: 1200px)').matches] from:body",
		},
		Child: &widget.View{},
	}
}

func (qq *ListDirPartial) sortUpdateTrigger(currentDirID, selectedFileID string) *widget.Container {
	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: "browseLifecycleRefresh",
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:   qq.EndpointWithParams(actionx.ResponseWrapperNone, ""),
			HxVals:   util.JSON(qq.Data(currentDirID, selectedFileID)),
			HxTarget: "#innerContent",
			HxSwap:   "innerHTML",
			HxTrigger: event.HxTrigger(event.SortByUpdated, event.FileListPreferencesUpdated,
				event.FileDeleted, event.FileMoved, event.FileVersionMerged),
			HxInclude: "#search",
			HxOn: &widget.HxOn{
				Event: "htmx:before-request",
				Handler: "if (event.detail.elt === this && " +
					"!window.location.pathname.includes('/browse/')) event.preventDefault()",
			},
		},
		Child: &widget.View{},
	}
}

func (qq *ListDirPartial) pageSize() int {
	return 50
}

func (qq *ListDirPartial) filesList(
	ctx ctxx.Context,
	state *ListDirPartialState,
	dir *filemodel.File,
	data *ListDirPartialData,
	offset int,
) renderable.Renderable {
	queryResult := qq.fileQueryService.Query(
		ctx,
		state,
		data,
		offset,
		qq.pageSize(),
		qq.applyPropertyFilter,
	)
	preferences := filelistpreference.NewFileListPreferencesFromValue(ctx.MainCtx().Account.FileListPreferences)

	// Build only the rows of the active view; table rows replace list items.
	var content widget.IWidget
	if preferences.IsTable() && len(queryResult.Children) > 0 {
		content = qq.fileTable(ctx, state, data, offset, queryResult, preferences)
	} else {
		content = &widget.List{
			Children: qq.filesListItemsFromQueryResult(ctx, state, data, offset, queryResult),
		}
	}

	if len(queryResult.Children) == 0 && (state.hasActiveFilter() || state.hasActiveSearch()) {
		headline := widget.T("No matching files.")
		if ctx.SpaceCtx().Space.IsFolderMode {
			headline = widget.T("No matching files or folders.")
		}
		content = &widget.EmptyState{
			Icon:        widget.NewIcon("search_off"),
			Headline:    headline,
			Description: widget.T("Adjust the search or filters."),
		}
	} else if len(queryResult.Children) == 0 {
		var widgets []widget.IWidget
		headline := widget.T("No files available yet.")

		if ctx.SpaceCtx().Space.IsFolderMode {
			headline = widget.T("No files or folders available yet.")
			widgets = append(
				widgets,
				qq.actions.MakeDirCmd.ModalLink(
					qq.actions.MakeDirCmd.Data(dir.Data.PublicID.String(), ""),
					[]widget.IWidget{
						&widget.Button{
							Icon:  widget.NewIcon("create_new_folder"),
							Label: widget.T("Create folder"),
						},
					},
					"#"+qq.actions.ListDirPartial.WrapperID(),
				),
			)
		}

		widgets = append(
			widgets,
			&widget.Link{
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:        qq.actions.FileUploadDialogPartial.Endpoint(),
					HxVals:        util.JSON(qq.actions.FileUploadDialogPartial.Data(dir.Data.PublicID.String(), false)),
					LoadInPopover: true,
				},
				Child: &widget.Button{
					Icon:  widget.NewIcon("upload_file"),
					Label: widget.T("Upload file"),
				},
			},
		)

		content = &widget.EmptyState{
			Icon:     widget.NewIcon("description"),
			Headline: headline,
			// Description: NewText("There are no directories or files available yet, you can create"),
			Actions: widgets,
		}
	}

	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.FileListID(),
		},
		Children: content,
		HTMXAttrs: widget.HTMXAttrs{
			HxPost: qq.EndpointWithParams(actionx.ResponseWrapperNone, "#"+qq.FileListID()),
			// HxPost:    qq.EndpointWithState(state, actionx.ResponseWrapperNone, "#"+qq.WrapperID()),
			// state is necessary because tags are not rendered if modal is closed
			HxVals:   util.JSON(data), // overrides form fields, must be added via HxInclude
			HxTarget: "#" + qq.FileListID(),
			HxSwap:   "outerHTML",
			HxSync:   "this:replace",
			HxTrigger: strings.Join([]string{
				event.FilterTagsChanged.Handler(),
				event.DocumentTypeFilterChanged.Handler(),
				event.PropertyFilterChanged.Handler(),
				event.FileTypeFilterChanged.Handler(),
				event.FolderModeToggled.Handler(),
				event.SearchQueryUpdated.HandlerWithModifier("delay:100ms"),
				event.FileUploaded.Handler(),
				event.ZIPArchiveUnzipped.Handler(),
				event.DirectoryCreated.Handler(),
				event.FileUpdated.Handler(),
				event.FilePropertyUpdated.Handler(),
				event.FileDocumentTypeUpdated.Handler(),
				event.TagCreated.Handler(),
				event.TagUpdated.Handler(),
				event.TagDeleted.Handler(),
			}, ", "),
			HxInclude: "#search",
			// Navigation updates the URL before morph settles. Ignore late notifications
			// for an outgoing island instead of rendering it in the new capability.
			HxOn: &widget.HxOn{
				Event: "htmx:before-request",
				Handler: "if (event.detail.elt === this && " +
					"!window.location.pathname.includes('/browse/')) event.preventDefault()",
			},
		},
	}

}

func (qq *ListDirPartial) filesListItems(
	ctx ctxx.Context,
	state *ListDirPartialState,
	data *ListDirPartialData,
	offset int,
) []widget.IWidget {
	queryResult := qq.fileQueryService.Query(
		ctx,
		state,
		data,
		offset,
		qq.pageSize(),
		qq.applyPropertyFilter,
	)
	return qq.filesListItemsFromQueryResult(ctx, state, data, offset, queryResult)
}

func (qq *ListDirPartial) filesListItemsFromQueryResult(
	ctx ctxx.Context,
	state *ListDirPartialState,
	data *ListDirPartialData,
	offset int,
	queryResult *ListDirFileQueryResult,
) []widget.IWidget {
	var fileListItems []widget.IWidget

	currentDir := queryResult.CurrentDir
	children := queryResult.Children
	hasMore := queryResult.HasMore
	childParentFullPaths := queryResult.ChildParentFullPaths

	for _, child := range children {
		if !child.IsDirectory {
			continue
		}

		fullPath := ""
		if state.IsRecursive {
			fullPath = childParentFullPaths[child.ParentID]
		}

		childCounts := queryResult.ChildCounts[child.ID]
		fileListItems = append(fileListItems, qq.actions.FileListItemPartial.DirectoryListItemWithCounts(
			ctx,
			currentDir.PublicID.String(),
			child,
			fullPath,
			state.IsRecursive,
			state.isSortedByDate(),
			childCounts.DirectoryCount,
			childCounts.FileCount,
		))
	}
	for _, child := range children {
		if child.IsDirectory {
			continue
		}

		fullPath := ""
		if state.IsRecursive {
			fullPath = childParentFullPaths[child.ParentID]
		}

		fileListItems = append(fileListItems, qq.actions.FileListItemPartial.fileListItem(
			ctx,
			data.CurrentDirID,
			child,
			fullPath,
			child.PublicID.String() == data.SelectedFileID,
			// data.SelectedFileID != 0,
			state.IsRecursive && ctx.SpaceCtx().Space.IsFolderMode,
			state.isSortedByDate(),
		))
	}

	if hasMore {
		fileListItems = append(fileListItems, &widget.ListItem{
			Widget: widget.Widget[widget.ListItem]{
				ID: "listDirLoadMore",
			},
			Headline: widget.T("Loading more…"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:    qq.Endpoint() + "?offset=" + strconv.Itoa(offset+qq.pageSize()), // FIXME
				HxTrigger: "intersect once",
				HxTarget:  "#listDirLoadMore",
				HxSwap:    "outerHTML",
			},
		})
	}

	return fileListItems
}

func (qq *ListDirPartial) appBar(
	ctx ctxx.Context,
	state *ListDirPartialState,
	dir *filemodel.File,
) *widget.AppBar {
	var leadingButton widget.IWidget

	if dir.Data.ParentID != 0 {
		parent, err := dir.Parent(ctx)
		if err != nil {
			log.Println(err)
			panic(err)
		}
		leadingButton = &widget.IconButton{
			Icon:    "arrow_back",
			Tooltip: widget.T("Back to parent folder"),
			HTMXAttrs: widget.HTMXAttrs{
				HxGet:     route.Browse(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, parent.Data.PublicID.String()),
				HxHeaders: autil.PreserveStateHeader(),
				HxSwap: fmt.Sprintf(
					// duplicate in FileListItemPartial
					// bottom instead of top prevents small jump on nav
					// TODO long query is not ideal because it is error prone, but spaces are not allowed in htmx...
					"innerHTML show:#%s>div>.js-list>.js-list-item:first-child:bottom",
					qq.FileListID(),
				),
			},
		}
	} else if ctx.SpaceCtx().Space.IsFolderMode {
		leadingButton = &widget.Icon{
			Name: "folder_open",
		}
	} else {
		leadingButton = &widget.Icon{
			Name: "folder_open", // TODO folder_open or hub or home?
		}
	}

	supportingText := widget.T("Search")
	supportingTextAltMobile := widget.Tu(dir.Data.Name)
	if ctx.SpaceCtx().Space.IsFolderMode && dir.Data.ID != ctx.SpaceCtx().SpaceRootDir().ID {
		supportingText = widget.Tf("Search in «%s»", dir.Data.Name)
	}

	return &widget.AppBar{
		Leading:          leadingButton,
		LeadingAltMobile: partial.NewNavigationRailToggle(),
		Title:            widget.Tu(dir.Data.Name),
		Actions: []widget.IWidget{
			qq.fileListViewButton(ctx),
			qq.sortMenuButton(ctx, state, false),
			qq.filtersButton(ctx, state, dir.Data.PublicID.String()),
		},
		Search: &widget.Search{
			Widget: widget.Widget[widget.Search]{
				ID: "search",
			},
			Name:                    "SearchQuery",
			Value:                   state.searchQueryRaw,
			SupportingText:          supportingText,
			SupportingTextAltMobile: supportingTextAltMobile,
			HTMXAttrs: widget.HTMXAttrs{
				HxOn: event.SearchQueryUpdated.HxOnWithSearchQueryParamAndRankSortReset("input", "q"),
			},
		},
	}
}

func (qq *ListDirPartial) sortMenuButton(
	ctx ctxx.Context,
	state *ListDirPartialState,
	isOOB bool,
) *widget.Container {
	swapOOB := ""
	if isOOB {
		swapOOB = "outerHTML"
	}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: "browseSortFilesButton",
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxSwapOOB: swapOOB,
		},
		Child: &widget.IconButton{
			Icon:    "sort",
			Tooltip: widget.T("Sort files"),
			Children: acommon.NewSortListContextMenuWidget().Widget(
				state.SortBy,
				sortByName,
				state.hasActiveSearch(),
			),
		},
	}
}

func (qq *ListDirPartial) fileListViewButton(
	ctx ctxx.Context,
) *widget.IconButton {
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

func (qq *ListDirPartial) fileListViewMenu(
	ctx ctxx.Context,
	preferences *filelistpreference.FileListPreferences,
) *widget.Menu {
	items := []*widget.MenuItem{
		qq.fileListViewMenuItem(
			widget.T("List"),
			"list",
			preferences.ViewMode == filelistpreference.FileListViewModeList,
		),
		qq.fileListViewMenuItem(
			widget.T("Table"),
			"table",
			preferences.ViewMode == filelistpreference.FileListViewModeTable,
		),
	}
	if !preferences.IsTable() {
		return &widget.Menu{
			Widget: widget.Widget[widget.Menu]{
				ID: "fileListViewMenu",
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
			ID: "fileListViewMenu",
		},
		Position: widget.PositionLeft,
		Items:    items,
	}
}

func (qq *ListDirPartial) fileListViewMenuItem(
	label *widget.Text,
	viewMode string,
	isSelected bool,
) *widget.MenuItem {
	data := qq.actions.UpdateFileListPreferencesCmd.Data()
	data.ViewMode = viewMode
	return &widget.MenuItem{
		Label:          label,
		RadioGroupName: "FileListViewMode",
		RadioValue:     viewMode,
		IsSelected:     isSelected,
		HTMXAttrs:      qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *ListDirPartial) fileListColumnMenuItem(
	label *widget.Text,
	column string,
	isChecked bool,
) *widget.MenuItem {
	data := qq.actions.UpdateFileListPreferencesCmd.Data()
	data.BuiltInColumn = column
	return &widget.MenuItem{
		Label:         label,
		CheckboxName:  "FileListColumn",
		CheckboxValue: column,
		IsChecked:     isChecked,
		HTMXAttrs:     qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *ListDirPartial) fileListTagsMenuItem(
	label *widget.Text,
	showTags bool,
	isChecked bool,
) *widget.MenuItem {
	data := qq.actions.UpdateFileListPreferencesCmd.Data()
	data.ShowTags = &showTags
	return &widget.MenuItem{
		Label:         label,
		CheckboxName:  "FileListTags",
		CheckboxValue: "tags",
		IsChecked:     isChecked,
		HTMXAttrs:     qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *ListDirPartial) fileListPropertyMenuItem(
	label *widget.Text,
	propertyID int64,
	isChecked bool,
) *widget.MenuItem {
	data := qq.actions.UpdateFileListPreferencesCmd.Data()
	data.PropertyID = propertyID
	return &widget.MenuItem{
		Label:         label,
		CheckboxName:  "FileListProperty",
		CheckboxValue: strconv.FormatInt(propertyID, 10),
		IsChecked:     isChecked,
		HTMXAttrs:     qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *ListDirPartial) fileListTagGroupMenuItem(
	label *widget.Text,
	tagGroupID int64,
	isChecked bool,
) *widget.MenuItem {
	data := qq.actions.UpdateFileListPreferencesCmd.Data()
	data.TagGroupID = tagGroupID
	return &widget.MenuItem{
		Label:         label,
		CheckboxName:  "FileListTagGroup",
		CheckboxValue: strconv.FormatInt(tagGroupID, 10),
		IsChecked:     isChecked,
		HTMXAttrs:     qq.fileListPreferencesMenuItemAttrs(data),
	}
}

func (qq *ListDirPartial) fileListPreferencesMenuItemAttrs(
	data *UpdateFileListPreferencesCmdData,
) widget.HTMXAttrs {
	return widget.HTMXAttrs{
		HxPost: qq.actions.UpdateFileListPreferencesCmd.Endpoint(),
		HxVals: util.JSON(data),
		HxSwap: "none",
	}
}

func (qq *ListDirPartial) filtersButtonID() string {
	return "filtersBtn"
}

// filtersButton toggles the filters side sheet and is selected while a filter is active
func (qq *ListDirPartial) filtersButton(
	ctx ctxx.Context,
	listDirState *ListDirPartialState,
	currentDirID string,
) *widget.Container {
	hxTrigger := ""
	hxPost := qq.actions.FiltersDialog.Endpoint()
	var hxOn *widget.HxOn
	if listDirState.ActiveSideSheet == qq.actions.FiltersDialog.ID() { // is open
		if !ctx.VisitorCtx().IsHTMXRequest {
			hxTrigger = "load" // leads to strange issues if done on htmx requests
		} else {
			hxPost = ""
		}
		hxOn = event.CloseSideSheet.HxOn("click")
	} else { // closed
		hxOn = event.SideSheetToggled.HxOn("click")
	}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: qq.filtersButtonID(),
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:   qq.Endpoint(),
			HxVals:   util.JSON(qq.Data(currentDirID, "")),
			HxTarget: "#" + qq.filtersButtonID(),
			HxSwap:   "outerHTML",
			HxTrigger: event.HxTrigger(
				event.FilterTagsChanged,
				event.DocumentTypeFilterChanged,
				event.PropertyFilterChanged,
				event.FileTypeFilterChanged,
				event.SideSheetToggled,
			),
		},
		Child: &widget.IconButton{
			Icon:       "filter_alt",
			Tooltip:    widget.T("Filters"),
			Label:      widget.T("Filters"),
			IsSelected: listDirState.hasActiveFilter(),
			HTMXAttrs: widget.HTMXAttrs{
				Role:          "button",
				HxTrigger:     hxTrigger,
				HxPost:        hxPost,
				HxVals:        util.JSON(qq.actions.FiltersDialog.Data(currentDirID)),
				LoadInPopover: true,
				HxOn:          hxOn,
			},
		},
	}
}

func (qq *ListDirPartial) applyPropertyFilter(ctx ctxx.Context, query *enttenant.FileQuery, state *ListDirPartialState) *enttenant.FileQuery {
	var propertyIDs []int64
	for _, propertyFilter := range state.PropertyValues {
		propertyIDs = append(propertyIDs, propertyFilter.PropertyID)
	}
	slices.Sort(propertyIDs)
	propertyIDs = slices.Compact(propertyIDs) // must be sorted

	if len(propertyIDs) == 0 {
		return query
	}

	propertiesx := ctx.SpaceCtx().Space.QueryProperties().Where(property.IDIn(propertyIDs...)).AllX(ctx)
	propertiesByID := make(map[int64]*enttenant.Property, len(propertiesx))
	for _, propertyx := range propertiesx {
		propertiesByID[propertyx.ID] = propertyx
	}

	for _, propertyFilter := range state.PropertyValues {
		propertyx, ok := propertiesByID[propertyFilter.PropertyID]
		if !ok {
			log.Println("ignoring unavailable browser field filter")
			continue
		}
		// An enabled but not yet configured UI filter must not change the query.
		if propertyFilter.Value == "" ||
			(propertyFilter.Operator == "" && propertyx.Type != fieldtype.Checkbox) {
			continue
		}
		if propertyx.Type == fieldtype.Date && propertyFilter.Operator == "between" {
			parts := strings.SplitN(propertyFilter.Value, ",", 2)
			for index, raw := range parts {
				if raw == "" {
					continue
				}
				operator := "greater_than_or_equal"
				if index == 1 {
					operator = "less_than_or_equal"
				}
				query = qq.applyTypedPropertyFilter(query, propertyx, operator, raw)
			}
			continue
		}
		query = qq.applyTypedPropertyFilter(query, propertyx, propertyFilter.Operator, propertyFilter.Value)
	}

	return query
}

func (qq *ListDirPartial) applyTypedPropertyFilter(
	query *enttenant.FileQuery, propertyx *enttenant.Property, operator, raw string,
) *enttenant.FileQuery {
	value, err := browserPropertyFilterValue(propertyx.Type, raw)
	if err != nil {
		log.Println(err)
		return query
	}
	filter, err := propertymodel.NewFilePropertyFilter(propertyx.ID, operator, value, nil)
	if err != nil {
		log.Println(err)
		return query
	}
	return filter.Apply(query)
}

func browserPropertyFilterValue(
	propertyType fieldtype.FieldType, raw string,
) (propertymodel.FilePropertyValue, error) {
	switch propertyType {
	case fieldtype.Text:
		return propertymodel.NewTextFilePropertyValue(raw), nil
	case fieldtype.Number:
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return propertymodel.FilePropertyValue{}, err
		}
		return propertymodel.NewNumberFilePropertyValue(value)
	case fieldtype.Money:
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return propertymodel.FilePropertyValue{}, err
		}
		return propertymodel.NewDecimalMoneyFilePropertyValue(value)
	case fieldtype.Date:
		value, err := timex.ParseDate(raw)
		if err != nil {
			return propertymodel.FilePropertyValue{}, err
		}
		return propertymodel.NewDateFilePropertyValue(value)
	case fieldtype.Checkbox:
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return propertymodel.FilePropertyValue{}, err
		}
		return propertymodel.NewCheckboxFilePropertyValue(value), nil
	default:
		return propertymodel.FilePropertyValue{}, fmt.Errorf("unknown field filter type")
	}
}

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
	cells := tableColumns.Cells(ctx, filex, func() *widget.TableCell {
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
) *widget.TableCell {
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

	return &widget.TableCell{
		Leading: icon,
		Child:   widget.Tu(name),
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
