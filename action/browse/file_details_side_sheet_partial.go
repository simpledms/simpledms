package browse

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type FileDetailsSideSheetPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewFileDetailsSideSheetPartial(infra *common.Infra, actions *Actions) *FileDetailsSideSheetPartial {
	config := actionx.NewConfig(actions.Route("file-details-side-sheet-partial"), true)
	return &FileDetailsSideSheetPartial{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *FileDetailsSideSheetPartial) Data(currentDirID string, fileID string) *FileDetailsSideSheetPartialData {
	return &FileDetailsSideSheetPartialData{
		CurrentDirID: currentDirID,
		FileID:       fileID,
	}
}

func (qq *FileDetailsSideSheetPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[FileDetailsSideSheetPartialData](rw, req, ctx)
	if err != nil {
		return err
	}
	state := autil.StateX[FilePreviewPartialState](rw, req)

	view, err := qq.Widget(ctx, data, state)
	if err != nil {
		return err
	}
	return qq.infra.Renderer().Render(rw, ctx, view)
}

func (qq *FileDetailsSideSheetPartial) Widget(
	ctx ctxx.Context,
	data *FileDetailsSideSheetPartialData,
	state *FilePreviewPartialState,
) (*widget.Dialog, error) {
	// if listDirState.OpenDialog == qq.ID() {
	// TODO remove state from URL
	// return &wx.View{}
	// }

	fileTabs, err := qq.actions.FileTabsPartial.Widget(ctx, state, data.CurrentDirID, data.FileID)
	if err != nil {
		return nil, err
	}

	return &widget.Dialog{
		Widget: widget.Widget[widget.Dialog]{
			ID: qq.ID(),
		},
		Headline:                   widget.T("Details"),
		IsOpenOnLoadOnLargeScreens: true,
		// allows for quick back and forth on mobile devices
		KeepInDOMOnClose: true,
		IsOpenOnLoad:     state.ActiveSideSheet == qq.ID(),
		Layout:           widget.DialogLayoutSideSheet,
		Child:            fileTabs,
	}, nil
}

func (qq *FileDetailsSideSheetPartial) ID() string {
	return "fileDetailsSideSheet"
}
