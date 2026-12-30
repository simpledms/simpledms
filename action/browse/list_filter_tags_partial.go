package browse

import (
	"fmt"
	"maps"
	"slices"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/tag"
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

type ListFilterTagsPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewListFilterTagsPartial(infra *common.Infra, actions *Actions) *ListFilterTagsPartial {
	return &ListFilterTagsPartial{
		infra:   infra,
		actions: actions,
		Config: actionx.NewConfig(
			actions.Route("list-filter-tags-partial"),
			true,
		),
	}
}

func (qq *ListFilterTagsPartial) Data(currentDirID string) *ListFilterTagsPartialData {
	return &ListFilterTagsPartialData{
		CurrentDirID: currentDirID,
	}
}

func (qq *ListFilterTagsPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[ListFilterTagsPartialData](rw, req, ctx)
	if err != nil {
		return err
	}
	state := autil.StateX[ListFilterTagsPartialState](rw, req)
	if req.Header.Get("HX-Target") == qq.id() {
		return qq.infra.Renderer().Render(rw, ctx, qq.Widget(ctx, data.CurrentDirID, state.CheckedTagIDs))
	}

	return qq.infra.Renderer().Render(
		rw,
		ctx,
		autil.WrapWidget(
			widget.T("Tags | Filter"),
			nil,
			qq.Widget(ctx, data.CurrentDirID, state.CheckedTagIDs),
			actionx.ResponseWrapperDialog,
			widget.DialogLayoutDefault,
		),
	)
}

// TODO duplicate in search
func (qq *ListFilterTagsPartial) Widget(
	ctx ctxx.Context,
	currentDirID string,
	checkedTagIDs []int,
) renderable.Renderable {
	tagsInScope := ctx.SpaceCtx().Space.QueryTags().
		Where(tag.TypeNEQ(tagtype.Group)). // files cannot have groups
		WithGroup().
		Order(tag.ByName()).
		Unique(true).
		AllX(ctx)

	if len(tagsInScope) == 0 {
		return &widget.EmptyState{
			Headline: widget.T("No tags available yet."),
			Actions: []widget.IWidget{
				&widget.Button{
					Icon:  widget.NewIcon("label"),
					Label: widget.T("Manage tags"),
					HTMXAttrs: widget.HTMXAttrs{
						HxGet: route.ManageTags(ctx.SpaceCtx().TenantID, ctx.SpaceCtx().SpaceID),
					},
				},
			},
		}
	}

	// var chips []*Chip
	var chips []*widget.FilterChip
	groups := map[string][]*widget.FilterChip{}

	for _, tagx := range tagsInScope {
		icon := "label"
		if tagx.Type == tagtype.Super {
			icon = "label_important"
		}

		// TODO indicate if a composed tag, by color?
		chip := &widget.FilterChip{
			Widget: widget.Widget[widget.FilterChip]{
				ID: fmt.Sprintf("tagFilter-%d", tagx.ID),
			},
			Label:       widget.Tu(tagx.Name),
			LeadingIcon: icon,
			IsChecked:   slices.Contains(checkedTagIDs, int(tagx.ID)), // TODO cast okay?
			HTMXAttrs: widget.HTMXAttrs{
				HxPost: qq.actions.ToggleTagFilterCmd.Endpoint(),
				HxVals: util.JSON(qq.actions.ToggleTagFilterCmd.Data(currentDirID, tagx.ID)),
				HxSwap: "none",
				HxSync: qq.actions.FiltersDialog.HxSync(),
			},
		}

		if tagx.Edges.Group != nil {
			groupName := tagx.Edges.Group.Name
			groupChips, found := groups[groupName]
			if !found {
				groupChips = []*widget.FilterChip{}
			}
			groupChips = append(groupChips, chip)
			groups[groupName] = groupChips
		} else {
			chips = append(chips, chip)
		}
	}

	var children []widget.IWidget
	if len(chips) > 0 {
		children = append(children, &widget.Container{
			Gap:   true,
			Child: chips,
		})
	}

	for _, groupKey := range slices.Sorted(maps.Keys(groups)) {
		groupChips := groups[groupKey]

		children = append(children, &widget.Column{
			GapYSize:         widget.Gap2,
			NoOverflowHidden: true,
			AutoHeight:       true,
			Children: []widget.IWidget{
				widget.NewLabel(widget.LabelTypeLg, widget.Tu(groupKey)),
				&widget.Container{
					Gap:   true,
					Child: groupChips,
				},
			},
		})
	}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: qq.id(),
		},
		// refresh is necessary when the filters are reset
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:    qq.Endpoint(),
			HxVals:    util.JSON(qq.Data(currentDirID)),
			HxTarget:  "#" + qq.id(),
			HxSwap:    "outerHTML",
			HxTrigger: event.HxTrigger(event.FilterTagsChanged),
		},
		GapY:  true,
		Child: children,
	}
}

func (qq *ListFilterTagsPartial) id() string {
	return "filterTags"
}
