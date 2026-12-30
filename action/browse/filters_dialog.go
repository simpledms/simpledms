package browse

import (
	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type FiltersDialog struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewFiltersDialog(infra *common.Infra, actions *Actions) *FiltersDialog {
	config := actionx.NewConfig(
		actions.Route("filters-dialog"),
		true,
	)
	return &FiltersDialog{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *FiltersDialog) Data(currentDirID string) *FiltersDialogData {
	return &FiltersDialogData{
		CurrentDirID: currentDirID,
	}
}

func (qq *FiltersDialog) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[FiltersDialogData](rw, req, ctx)
	if err != nil {
		return err
	}
	state := listDirStateX(rw, req, ctx)
	if req.Header.Get("HX-Target") == qq.resetButtonID() {
		return qq.infra.Renderer().Render(rw, ctx, qq.resetButton(state, data.CurrentDirID))
	}
	content, err := qq.Widget(ctx, data, state)
	if err != nil {
		return err
	}

	return qq.infra.Renderer().Render(
		rw,
		ctx,
		content,
	)
}

func (qq *FiltersDialog) Widget(
	ctx ctxx.Context,
	data *FiltersDialogData,
	listDirState *ListDirPartialState,
) (*widget.Dialog, error) {
	tabs, err := qq.actions.FilterTabsPartial.Widget(ctx, listDirState, data.CurrentDirID)
	if err != nil {
		return nil, err
	}
	return &widget.Dialog{
		Widget: widget.Widget[widget.Dialog]{
			ID: qq.ID(),
		},
		Headline:     widget.T("Filters"),
		IsOpenOnLoad: true,
		Layout:       widget.DialogLayoutSideSheet,
		HeaderActions: []widget.IWidget{
			qq.resetButton(listDirState, data.CurrentDirID),
		},
		Child: tabs,
	}, nil
}

// resetButton is empty while no filter is active; it refreshes itself when a filter changes.
func (qq *FiltersDialog) resetButton(
	listDirState *ListDirPartialState,
	currentDirID string,
) *widget.Container {
	var button widget.IWidget
	if listDirState.hasActiveFilter() {
		button = &widget.IconButton{
			Icon:    "filter_alt_off",
			Tooltip: widget.T("Reset filters"),
			Label:   widget.T("Reset filters"),
			HTMXAttrs: widget.HTMXAttrs{
				Role:   "button",
				HxPost: qq.actions.ResetFiltersCmd.Endpoint(),
				HxVals: util.JSON(qq.actions.ResetFiltersCmd.Data(currentDirID)),
				HxSwap: "none",
				HxSync: qq.HxSync(),
			},
		}
	}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: qq.resetButtonID(),
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:   qq.Endpoint(),
			HxVals:   util.JSON(qq.Data(currentDirID)),
			HxTarget: "#" + qq.resetButtonID(),
			HxSwap:   "outerHTML",
			HxTrigger: event.HxTrigger(
				event.FilterTagsChanged,
				event.DocumentTypeFilterChanged,
				event.PropertyFilterChanged,
				event.FileTypeFilterChanged,
			),
		},
		Child: button,
	}
}

func (qq *FiltersDialog) ID() string {
	return "filtersDialog"
}

// HxSync queues the commands of all filters. Each one changes the filter state in the current URL,
// so parallel ones would overwrite each other. A queued command is only sent if its element still
// exists, so the elements need stable IDs to survive the reload of the filters.
func (qq *FiltersDialog) HxSync() string {
	return "#" + qq.ID() + ":queue all"
}

func (qq *FiltersDialog) resetButtonID() string {
	return "resetFiltersBtn"
}
