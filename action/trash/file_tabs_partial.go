package trash

import (
	"strings"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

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

func (qq *FileTabsPartial) Data(fileID, activeTab string) *FileTabsPartialData {
	return &FileTabsPartialData{
		FileID:    fileID,
		ActiveTab: activeTab,
	}
}

func (qq *FileTabsPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[FileTabsPartialData](rw, req, ctx)
	if err != nil {
		return err
	}

	state := autil.StateX[FileTabsPartialState](rw, req)
	state.ActiveTab = data.ActiveTab

	rw.Header().Set("HX-Push-Url", route.TrashFileWithState(state)(ctx.TenantCtx().TenantID, ctx.SpaceCtx().SpaceID, data.FileID))

	view, err := qq.Widget(ctx, state, data.FileID)
	if err != nil {
		return err
	}
	return qq.infra.Renderer().Render(rw, ctx, view)
}

func (qq *FileTabsPartial) Widget(
	ctx ctxx.Context,
	state *FileTabsPartialState,
	fileID string,
) (*widget.TabBar, error) {
	activeTab := strings.ToLower(state.ActiveTab)
	var activeTabContent widget.IWidget

	switch activeTab {
	case "notes":
		activeTabContent = qq.actions.Browse.DocumentNotesPartial.Widget(
			ctx, qq.actions.Browse.DocumentNotesPartial.Data(fileID))
	case "metadata", "":
		activeTabContent = qq.actions.FileMetadataPartial.Widget(ctx, qq.actions.FileMetadataPartial.Data(fileID))
	case "tags":
		activeTabContent = qq.actions.FileTagsPartial.Widget(ctx, qq.actions.FileTagsPartial.Data(fileID))
	case "fields":
		content, err := qq.actions.Browse.FilePropertiesPartial.Widget(
			ctx,
			qq.actions.Browse.FilePropertiesPartial.Data(fileID),
		)
		if err != nil {
			return nil, err
		}
		activeTabContent = content
	case "info":
		activeTabContent = qq.actions.FileInfoPartial.Widget(
			ctx,
			qq.actions.FileInfoPartial.Data(fileID),
		)
	case "versions":
		content, err := qq.actions.Browse.FileVersionsPartial.Widget(
			ctx,
			qq.actions.Browse.FileVersionsPartial.Data(fileID),
		)
		if err != nil {
			return nil, err
		}
		activeTabContent = content
	default:
		activeTabContent = qq.actions.FileMetadataPartial.Widget(ctx, qq.actions.FileMetadataPartial.Data(fileID))
	}

	// always the same, because every tab targets the bar that an earlier answer rendered
	tabsID := "trashFileTabs"
	return &widget.TabBar{
		Widget: widget.Widget[widget.TabBar]{
			ID: tabsID,
		},
		ActiveTab: activeTab,
		IsFlowing: true,
		Tabs: []*widget.Tab{
			{
				Label: widget.T("Metadata"),
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:   qq.Endpoint(),
					HxVals:   util.JSON(qq.Data(fileID, "metadata")),
					HxTarget: "#" + tabsID,
					HxSwap:   "outerHTML",
				},
				IncreasedHeight: true,
			},
			{
				Label: widget.T("Tags"),
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:   qq.Endpoint(),
					HxVals:   util.JSON(qq.Data(fileID, "tags")),
					HxTarget: "#" + tabsID,
					HxSwap:   "outerHTML",
				},
				IncreasedHeight: true,
			},
			{
				Label: widget.T("Fields"),
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:   qq.Endpoint(),
					HxVals:   util.JSON(qq.Data(fileID, "fields")),
					HxTarget: "#" + tabsID,
					HxSwap:   "outerHTML",
				},
				IncreasedHeight: true,
			},
			{
				Label: widget.T("Notes"),
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:   qq.Endpoint(),
					HxVals:   util.JSON(qq.Data(fileID, "notes")),
					HxTarget: "#" + tabsID,
					HxSwap:   "outerHTML",
				},
				IncreasedHeight: true,
			},
			{
				Label: widget.T("Info"),
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:   qq.Endpoint(),
					HxVals:   util.JSON(qq.Data(fileID, "info")),
					HxTarget: "#" + tabsID,
					HxSwap:   "outerHTML",
				},
				IncreasedHeight: true,
			},
			{
				Label: widget.T("Versions"),
				HTMXAttrs: widget.HTMXAttrs{
					HxPost:   qq.Endpoint(),
					HxVals:   util.JSON(qq.Data(fileID, "versions")),
					HxTarget: "#" + tabsID,
					HxSwap:   "outerHTML",
				},
				IncreasedHeight: true,
			},
		},
		ActiveTabContent: activeTabContent,
	}, nil
}
