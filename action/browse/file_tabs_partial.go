package browse

// package action

import (
	"log"
	"strings"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

// TODO rename to ShowFileTabsPartial?
type FileTabsPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewFileTabsPartial(infra *common.Infra, actions *Actions) *FileTabsPartial {
	return &FileTabsPartial{
		infra:   infra,
		actions: actions,
		Config: actionx.NewConfig(
			actions.Route("file-tabs-partial"),
			true,
		),
	}
}

func (qq *FileTabsPartial) Data(currentDirID, fileID, activeTab string) *FileTabsPartialData {
	return &FileTabsPartialData{
		CurrentDirID: currentDirID,
		FileID:       fileID,
		ActiveTab:    activeTab,
	}
}

func (qq *FileTabsPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[FileTabsPartialData](rw, req, ctx)
	if err != nil {
		return err
	}

	state := autil.StateX[FilePreviewPartialState](rw, req)
	state.ActiveTab = data.ActiveTab

	rw.Header().Set("HX-Push-Url", route.BrowseFileWithState(state)(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, data.CurrentDirID, data.FileID))

	view, err := qq.Widget(ctx, state, data.CurrentDirID, data.FileID)
	if err != nil {
		return err
	}
	return qq.infra.Renderer().Render(rw, ctx, view)
}

// TODO enum instead of tabName
//
// nullableFile can be provided used if already loaded
// not necessary for all tabs, thus optional
func (qq *FileTabsPartial) Widget(
	ctx ctxx.Context,
	state *FilePreviewPartialState,
	dirID string,
	fileID string,
) (*widget.TabBar, error) {
	var activeTabContent renderable.Renderable

	activeTab := strings.ToLower(state.ActiveTab)
	duplicateTabContent, hasDuplicates := qq.nilableDuplicateTabContent(ctx, fileID)

	switch activeTab {
	case "notes":
		activeTabContent = qq.actions.DocumentNotesPartial.Widget(
			ctx, qq.actions.DocumentNotesPartial.Data(fileID))
	case "metadata", "":
		activeTabContent = qq.actions.FileAttributesPartial.Widget(
			ctx,
			qq.actions.FileAttributesPartial.Data(fileID),
		)
	case "fields":
		// TODO
		content, err := qq.actions.FilePropertiesPartial.Widget(
			ctx,
			qq.actions.FilePropertiesPartial.Data(fileID),
		)
		if err != nil {
			return nil, err
		}
		activeTabContent = content
	case "tags":
		activeTabContent = qq.actions.Tagging.AssignedTags.List.ListView(
			ctx,
			qq.actions.Tagging.AssignedTags.List.Data(fileID),
		)
	case "info":
		// TODO
		activeTabContent = qq.actions.FileInfoPartial.Widget(
			ctx,
			qq.actions.FileInfoPartial.Data(fileID),
		)
	case "versions":
		// TODO
		content, err := qq.actions.FileVersionsPartial.Widget(
			ctx,
			qq.actions.FileVersionsPartial.Data(fileID),
		)
		if err != nil {
			return nil, err
		}
		activeTabContent = content
	case "duplicates":
		if hasDuplicates {
			activeTabContent = duplicateTabContent
		} else {
			activeTab = ""
			activeTabContent = qq.actions.FileAttributesPartial.Widget(
				ctx,
				qq.actions.FileAttributesPartial.Data(fileID),
			)
		}
	default:
		log.Println("tab name not supported, was", activeTab)

		// necessary for example when files are moved from inbox, activeTab
		// "move" is preserved in these cases

		activeTab = ""
		// TODO remove activeTab from URL
		activeTabContent = qq.actions.FileAttributesPartial.Widget(
			ctx,
			qq.actions.FileAttributesPartial.Data(fileID),
		)
	}

	tabsID := qq.ID()
	tabs := []*widget.Tab{
		{
			Label: widget.T("Metadata"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:   qq.Endpoint(),
				HxVals:   util.JSON(qq.Data(dirID, fileID, "metadata")),
				HxTarget: "#" + tabsID,
				HxSwap:   "outerHTML",
			},
			IncreasedHeight: true,
		},
		{
			Label: widget.T("Tags"),
			Badge: qq.actions.Tagging.AssignedTags.Count.Badge(ctx, fileID),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:   qq.Endpoint(),
				HxVals:   util.JSON(qq.Data(dirID, fileID, "tags")),
				HxTarget: "#" + tabsID,
				HxSwap:   "outerHTML",
			},
			IncreasedHeight: true,
		},
		{
			Label: widget.T("Fields"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:   qq.Endpoint(),
				HxVals:   util.JSON(qq.Data(dirID, fileID, "fields")),
				HxTarget: "#" + tabsID,
				HxSwap:   "outerHTML",
			},
			IncreasedHeight: true,
		},
		{
			Label: widget.T("Notes"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:   qq.Endpoint(),
				HxVals:   util.JSON(qq.Data(dirID, fileID, "notes")),
				HxTarget: "#" + tabsID,
				HxSwap:   "outerHTML",
			},
			IncreasedHeight: true,
		},
		{
			Label: widget.T("Info"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:   qq.Endpoint(),
				HxVals:   util.JSON(qq.Data(dirID, fileID, "info")),
				HxTarget: "#" + tabsID,
				HxSwap:   "outerHTML",
			},
			IncreasedHeight: true,
		},
		{
			Label: widget.T("Versions"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:   qq.Endpoint(),
				HxVals:   util.JSON(qq.Data(dirID, fileID, "versions")),
				HxTarget: "#" + tabsID,
				HxSwap:   "outerHTML",
			},
			IncreasedHeight: true,
		},
	}
	if hasDuplicates {
		tabs = append(tabs, &widget.Tab{
			Label: widget.T("Duplicates"),
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:   qq.Endpoint(),
				HxVals:   util.JSON(qq.Data(dirID, fileID, "duplicates")),
				HxTarget: "#" + tabsID,
				HxSwap:   "outerHTML",
			},
			IncreasedHeight: true,
		})
	}

	return &widget.TabBar{
		Widget: widget.Widget[widget.TabBar]{
			ID: tabsID,
		},
		ActiveTab:        activeTab,
		IsFlowing:        true,
		Tabs:             tabs,
		ActiveTabContent: activeTabContent,
	}, nil
}

func (qq *FileTabsPartial) nilableDuplicateTabContent(
	ctx ctxx.Context,
	fileID string,
) (*widget.ScrollableContent, bool) {
	content, _, hasDuplicates, err := qq.actions.DuplicateMatchesPartial.WidgetWithStatus(
		ctx,
		qq.actions.DuplicateMatchesPartial.Data(fileID),
	)
	if err != nil {
		log.Println(err)
		return &widget.ScrollableContent{
			MarginY:  true,
			Children: widget.NewBody(widget.BodyTypeSm, widget.T("Could not load duplicates.")),
		}, true
	}

	return content, hasDuplicates
}

func (qq *FileTabsPartial) ID() string {
	return "browseFileTabs"
}
