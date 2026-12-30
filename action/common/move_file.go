package common

import (
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"entgo.io/ent/dialect/sql"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/entquery"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/file"
	filemodel "github.com/simpledms/simpledms/model/tenant/file"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
)

type MoveFile struct {
	infra *common.Infra
	*actionx.Config
	*autil.FormHelper[MoveFileData]
}

func NewMoveFile(infra *common.Infra, config *actionx.Config) *MoveFile {
	return &MoveFile{
		infra:  infra,
		Config: config,
		FormHelper: autil.NewFormHelperX[MoveFileData](
			infra,
			config,
			widget.T("Move file"),
			widget.T("Move"),
		),
	}
}

func (qq *MoveFile) Data(fileID, currentDirID string) *MoveFileData {
	return &MoveFileData{
		FileID:       fileID,
		CurrentDirID: currentDirID,
		// Filename:     filename,
	}
}

func (qq *MoveFile) FormHandler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	if !ctx.SpaceCtx().Space.IsFolderMode {
		return e.NewHTTPErrorf(http.StatusMethodNotAllowed, "Only allowed in folder mode.")
	}

	data, err := autil.FormDataX[MoveFileFormData](rw, req, ctx, true)
	if err != nil {
		return err
	}

	state, err := autil.FormData[MoveFileState](rw, req, ctx)
	if err != nil {
		return err
	}

	hxTarget := req.URL.Query().Get("hx-target")
	wrapper := req.URL.Query().Get("wrapper")

	filex, err := qq.infra.FileRepo.Get(ctx, data.FileID)
	if err != nil {
		return err
	}

	var currentDir *filemodel.File
	if data.CurrentDirID == "" {
		// navigate from current directory
		currentDir, err = filex.Parent(ctx)
		if err != nil {
			log.Println(err)
			return err
		}
	} else {
		currentDir, err = qq.infra.FileRepo.Get(ctx, data.CurrentDirID)
		if err != nil {
			return err
		}
	}

	if data.Name == "" {
		data.Name = filex.Data.Name
	}

	// state := autil.StateX[MoveDirSate](rw, req)

	targetID := req.Header.Get("Hx-Target")
	switch {
	case targetID == qq.filesListID(): // used in search
		return qq.infra.Renderer().Render(rw, ctx, qq.formFilesList(
			ctx,
			currentDir,
			filex,
			hxTarget,
			state.SearchQuery,
			0,
		))
	case IsLoadMoreRow(targetID, "moveFile"):
		offset := 0
		offsetStr := req.URL.Query().Get("offset")
		if offsetStr != "" {
			offset, err = strconv.Atoi(offsetStr)
			if err != nil {
				log.Println(err)
				return err
			}
		}
		return qq.infra.Renderer().Render(rw, ctx, &widget.View{
			Children: qq.formFilesListItems(
				ctx,
				currentDir,
				filex,
				hxTarget,
				state.SearchQuery,
				offset,
			)},
		)
	}

	return qq.infra.Renderer().Render(rw, ctx,
		qq.Form(
			ctx,
			currentDir,
			filex,
			data,
			actionx.ResponseWrapper(wrapper),
			hxTarget,
			state.SearchQuery,
		),
	)
}

func (qq *MoveFile) popoverID() string {
	// random doesn't work on back (dir up) if unique;
	return "moveFilePopover"
}
func (qq *MoveFile) formID() string {
	return "moveFileForm"
}

// returns form, filex and currentDir
// TODO use FormHelper instead?
func (qq *MoveFile) Form(
	ctx ctxx.Context,
	currentDir *filemodel.File,
	filex *filemodel.File,
	data *MoveFileFormData,
	wrapper actionx.ResponseWrapper,
	hxTargetForm string,
	searchQuery string,
) renderable.Renderable {
	// The initial Inbox dialog resolves an empty destination to the root. Submit
	// that resolved directory too, even if the user does not navigate elsewhere.
	data.CurrentDirID = currentDir.Data.PublicID.String()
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
					&widget.Container{
						Child: []widget.IWidget{
							widget.NewLabel(widget.LabelTypeMd, widget.T("Current name")),
							widget.NewBody(widget.BodyTypeSm, widget.Tu(filex.Data.Name)),
						},
					},
				},
			},
		},
	}
	container := &widget.View{
		Children: []widget.IWidget{
			&widget.Search{
				Widget: widget.Widget[widget.Search]{
					ID: "moveSearch",
				},
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:    qq.FormEndpoint(),
					HxVals:    util.JSON(qq.Data(filex.Data.PublicID.String(), currentDir.Data.PublicID.String())),
					HxTarget:  "#" + qq.filesListID(),
					HxSync:    "this:replace",
					HxTrigger: "input from:#moveSearch delay:100ms",
					HxInclude: "#moveSearch, #" + qq.formID(),
				},
				Name:           "SearchQuery",
				Value:          searchQuery,
				SupportingText: widget.Tf("Search in «%s»", currentDir.Data.Name),
				Autofocus:      true,
			},
			qq.formFilesList(ctx, currentDir, filex, hxTargetForm, "", 0), // TODO
			form,
		},
	}

	// fileParentName := filex.QueryParent().OnlyX(ctx).Name

	headline := widget.Tf("Move file to «%s»", currentDir.Data.Name)
	if filex.Data.IsDirectory {
		headline = widget.Tf("Move folder to «%s»", currentDir.Data.Name)
	}

	return autil.WrapWidgetWithID(
		// fmt.Sprintf("Move «%s» from «%s» to «%s»", filex.Name, fileParentName, currentDir.Name),
		headline,
		widget.T("Move"),
		container,
		wrapper,
		widget.DialogLayoutStable,
		qq.popoverID(),
		qq.formID(),
	)
}

func (qq *MoveFile) pageSize() int {
	return 50
}

func (qq *MoveFile) formFilesList(
	ctx ctxx.Context,
	currentDir *filemodel.File,
	filex *filemodel.File,
	hxTargetForm string,
	searchQuery string,
	offset int,
) *widget.ScrollableContent {
	fileListItems := qq.formFilesListItems(ctx, currentDir, filex, hxTargetForm, searchQuery, offset)

	return &widget.ScrollableContent{
		Widget: widget.Widget[widget.ScrollableContent]{
			ID: qq.filesListID(),
		},
		HasMinHeight: true,
		Children: &widget.List{
			Children: fileListItems,
		},
	}
}

func (qq *MoveFile) formFilesListItems(
	ctx ctxx.Context,
	currentDir *filemodel.File,
	filex *filemodel.File,
	hxTargetForm string,
	searchQuery string,
	offset int,
) []widget.IWidget {
	// TODO process searchQuery and add breadcrumbs if search is used

	var childDirsQuery *enttenant.FileQuery

	if searchQuery == "" {
		childDirsQuery = currentDir.Data.
			QueryChildren().
			Where(file.IsDirectory(true))
	} else {
		childDirsQuery = ctx.TenantCtx().TTx.File.Query().
			Where(
				file.NameContains(searchQuery),
				file.IsDirectory(true),
			).
			Where(func(qs *sql.Selector) {
				// add dirs recursively from current dir if in search mode
				qs.Where(qq.descendantScopePredicate(qs.C(file.FieldID), currentDir.Data.ID, ctx.SpaceCtx().Space.ID))
			})
	}

	childDirs := childDirsQuery.Order(entquery.OrderFileName, file.ByID()).Offset(offset).Limit(qq.pageSize() + 1).AllX(ctx)
	hasMore := len(childDirs) > qq.pageSize()
	if hasMore {
		// conditional necessary to prevent out of bounce access
		childDirs = childDirs[:qq.pageSize()]
	}

	var fileListItems []widget.IWidget

	// TODO selectDir command with custom action...

	// not safe to do in condition above because data.CurrentDirID could be id of root
	currentDirIsRoot := currentDir.Data.ParentID == 0

	if !currentDirIsRoot && offset == 0 {
		parentDir, err := currentDir.Parent(ctx)
		if err != nil {
			log.Println(err)
			panic(err) // FIXME panic or okay?
		}
		fileListItems = append(fileListItems,
			&widget.ListItem{
				Leading:  widget.NewIcon("arrow_upward"),
				Headline: widget.T("Parent folder"),
				Type:     widget.ListItemTypeHelper,
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:    qq.FormEndpointWithParams(actionx.ResponseWrapperDialog, hxTargetForm),
					HxVals:    util.JSON(qq.Data(filex.Data.PublicID.String(), parentDir.Data.PublicID.String())),
					HxTarget:  "#" + qq.popoverID() + " .js-dialog-content",
					HxSelect:  ".js-dialog-content",
					HxSwap:    "outerHTML",
					HxInclude: "#" + qq.formID(),
				},
			},
		)
	}

	// load parent directory full paths for breadcrumbs
	var childDirParentFullPaths map[int64]string
	if searchQuery != "" {
		var childDirIDs []int64
		for _, childDir := range childDirs {
			childDirIDs = append(childDirIDs, childDir.ParentID)
		}

		slices.Sort(childDirIDs) // necessary for compact to work?
		childDirIDs = slices.Compact(childDirIDs)
		childDirParentFullPaths = qq.infra.FileSystem().FileTree().FullPathsByFileIDX(ctx, childDirIDs)
	}

	if len(childDirs) == 0 && offset == 0 {
		headline := widget.T("No subfolders available.")
		if searchQuery != "" {
			headline = widget.T("No matches found.")
		}
		fileListItems = append(fileListItems, &widget.ListItem{
			Headline: headline,
			Type:     widget.ListItemTypeHelper,
		})
	}

	for _, childDir := range childDirs {
		if childDir.ID == filex.Data.ID {
			// cannot be moved to itself
			continue
		}

		supportingText := ""
		if searchQuery != "" {
			fullPath, found := childDirParentFullPaths[childDir.ParentID]
			if found {
				breadcrumbElems := []string{widget.T("Home").String(ctx)}
				if fullPath != "" {
					breadcrumbElems = append(breadcrumbElems, strings.Split(fullPath, string(os.PathSeparator))...)
				}
				supportingText = strings.Join(breadcrumbElems, " » ")
			}
		}

		fileListItems = append(fileListItems,
			&widget.ListItem{
				// BackgroundColor: "beige",
				Leading:        widget.NewIcon("folder").SmallPadding().HorizontalPadding(),
				Headline:       widget.Tu(childDir.Name),
				SupportingText: widget.Tu(supportingText),
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:    qq.FormEndpointWithParams(actionx.ResponseWrapperDialog, hxTargetForm),
					HxVals:    util.JSON(qq.Data(filex.Data.PublicID.String(), childDir.PublicID.String())),
					HxTarget:  "#" + qq.popoverID() + " .js-dialog-content",
					HxSelect:  ".js-dialog-content",
					HxSwap:    "outerHTML",
					HxInclude: "#" + qq.formID(),
				},
			},
		)
	}

	if hasMore {
		rowID := NewLoadMoreRowID("moveFile")
		fileListItems = append(fileListItems, &widget.ListItem{
			Widget: widget.Widget[widget.ListItem]{
				ID: rowID,
			},
			Headline: widget.T("Loading more…"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost: qq.FormEndpoint() + "?offset=" + strconv.Itoa(offset+qq.pageSize()), // FIXME
				HxVals: util.JSON(struct {
					*MoveFileData
					MoveFileState
				}{
					qq.Data(filex.Data.PublicID.String(), currentDir.Data.PublicID.String()),
					MoveFileState{SearchQuery: searchQuery},
				}),
				HxTrigger: "intersect once",
				HxTarget:  "#" + rowID,
				HxSwap:    "outerHTML",
			},
		})
	}

	return fileListItems
}

func (qq *MoveFile) descendantScopePredicate(fileColumn string, rootID, spaceID int64) *sql.Predicate {
	return sql.In(fileColumn, qq.infra.FileSystem().FileTree().DescendantIDsSubQuery(rootID, spaceID))
}

func (qq *MoveFile) filesListID() string {
	return "filesList"
}
