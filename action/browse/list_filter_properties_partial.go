package browse

import (
	"fmt"
	"slices"
	"strings"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/db/enttenant/documenttype"
	"github.com/simpledms/simpledms/db/enttenant/property"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	"github.com/simpledms/simpledms/ui/renderable"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/ui/util"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
)

// TODO rename
type ListFilterPropertiesPartial struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewListFilterPropertiesPartial(infra *common.Infra, actions *Actions) *ListFilterPropertiesPartial {
	return &ListFilterPropertiesPartial{
		infra:   infra,
		actions: actions,
		Config: actionx.NewConfig(
			actions.Route("list-filter-properties-partial"),
			true,
		),
	}
}

func (qq *ListFilterPropertiesPartial) Data(currentDirID string, documentTypeID int64) *ListFilterPropertiesPartialData {
	return &ListFilterPropertiesPartialData{
		CurrentDirID:   currentDirID,
		DocumentTypeID: documentTypeID,
	}
}

func (qq *ListFilterPropertiesPartial) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[ListFilterPropertiesPartialData](rw, req, ctx)
	if err != nil {
		return err
	}

	state := listDirStateX(rw, req, ctx)

	return qq.infra.Renderer().Render(
		rw,
		ctx,
		qq.Widget(ctx, data, state),
	)
}

func (qq *ListFilterPropertiesPartial) Widget(
	ctx ctxx.Context,
	data *ListFilterPropertiesPartialData,
	state *ListDirPartialState,
) renderable.Renderable {
	// TODO only available ones?
	var propertiesx []*enttenant.Property
	if data.DocumentTypeID == 0 {
		propertiesx = ctx.SpaceCtx().Space.QueryProperties().Order(property.ByName()).AllX(ctx)
	} else {
		// TODO is this okay? or inefficient
		propertiesx = ctx.SpaceCtx().Space.
			QueryDocumentTypes().
			Where(documenttype.ID(data.DocumentTypeID)).
			QueryAttributes().
			QueryProperty().
			Order(property.ByName()).
			AllX(ctx)
	}

	if len(propertiesx) == 0 && data.DocumentTypeID != 0 {
		return &widget.EmptyState{
			Headline: widget.T("This document type has no fields."),
		}
	}
	if len(propertiesx) == 0 {
		return &widget.EmptyState{
			Headline: widget.T("No fields available yet."),
			Actions: []widget.IWidget{
				&widget.Button{
					Icon:  widget.NewIcon("tune"),
					Label: widget.T("Manage fields"),
					HTMXAttrs: widget.HTMXAttrs{
						HxGet: route.ManageProperties(
							ctx.SpaceCtx().TenantID, ctx.SpaceCtx().SpaceID,
						),
					},
				},
			},
		}
	}

	var chips []*widget.FilterChip
	var filters []widget.IWidget

	var children []widget.IWidget

	for _, propertyx := range propertiesx {
		isChecked := slices.ContainsFunc(state.PropertyValues, func(value PropertyFilterValue) bool {
			return value.PropertyID == propertyx.ID
		})

		chips = append(chips, &widget.FilterChip{
			Widget: widget.Widget[widget.FilterChip]{
				ID: fmt.Sprintf("propertyFilterChip-%d", propertyx.ID),
			},
			Label:     widget.Tu(propertyx.Name),
			IsChecked: isChecked,
			HTMXAttrs: widget.HTMXAttrs{
				HxPost:    qq.actions.TogglePropertyFilterCmd.Endpoint(),
				HxVals:    util.JSON(qq.actions.TogglePropertyFilterCmd.Data(data.CurrentDirID, propertyx.ID)),
				HxTrigger: "click",
				HxSwap:    "none",
				HxSync:    qq.actions.FiltersDialog.HxSync(),
			},
		})

		if isChecked {
			filters = append(filters, qq.filter(state, propertyx, data.CurrentDirID))
		}
	}

	children = append(children, &widget.Container{
		Gap:   true,
		Child: chips,
	})
	if len(filters) > 0 {
		children = append(children, filters)
	}

	if len(children) == 0 {
		children = append(children, widget.T("No fields available."))
	}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: qq.id(),
		},
		HTMXAttrs: widget.HTMXAttrs{
			HxPost:    qq.Endpoint(),
			HxVals:    util.JSON(data),
			HxTarget:  "#" + qq.id(),
			HxSwap:    "outerHTML",
			HxTrigger: event.HxTrigger(event.PropertyFilterChanged),
		},
		GapY: true,
		Child: &widget.Column{
			GapYSize: widget.Gap4,
			Children: children,
		},
	}
}

func (qq *ListFilterPropertiesPartial) filter(state *ListDirPartialState, propertyx *enttenant.Property, currentDirID string) widget.IWidget {
	valueIndex := slices.IndexFunc(state.PropertyValues, func(value PropertyFilterValue) bool {
		return value.PropertyID == propertyx.ID
	})
	var value PropertyFilterValue
	if valueIndex == -1 {
		value = PropertyFilterValue{
			PropertyID: propertyx.ID,
			// TODO default operator
		}
	} else {
		value = state.PropertyValues[valueIndex]
	}

	switch propertyx.Type {
	case fieldtype.Text:
		return qq.renderTextFilter(propertyx, value, currentDirID)
	case fieldtype.Number,
		fieldtype.Money,
		fieldtype.Date:
		return qq.renderNumberMoneyDateFilter(propertyx, value, currentDirID)
	case fieldtype.Checkbox:
		return qq.renderCheckboxFilter(propertyx, value, currentDirID)
	default:
		return &widget.View{}
	}
}

type operatorValue string

func (qq operatorValue) Equals(str string) bool {
	return string(qq) == str
}

func (qq operatorValue) String() string {
	return string(qq)
}

var (
	textOperatorValueContains   = operatorValue("contains")
	textOperatorValueStartsWith = operatorValue("starts_with")

	operatorValueEquals      = operatorValue("equals")
	operatorValueGreaterThan = operatorValue("greater_than")
	operatorValueLessThan    = operatorValue("less_than")
	operatorValueBetween     = operatorValue("between")

	checkboxOperatorValueIsChecked = operatorValue("is_checked")
)

func (qq *ListFilterPropertiesPartial) renderTextFilter(propertyx *enttenant.Property, value PropertyFilterValue, currentDirID string) widget.IWidget {
	if value.Operator == "" {
		value.Operator = textOperatorValueContains.String()
	}

	containerID := fmt.Sprintf("propertyFilter-%d", propertyx.ID)

	attrsFn := func(trigger string) widget.HTMXAttrs {
		return widget.HTMXAttrs{
			HxPost:    qq.actions.UpdatePropertyFilterCmd.Endpoint(),
			HxVals:    util.JSON(qq.actions.UpdatePropertyFilterCmd.Data(currentDirID, propertyx.ID)),
			HxSwap:    "none",
			HxSync:    qq.actions.FiltersDialog.HxSync(),
			HxInclude: fmt.Sprintf("#%s input", containerID),
			HxTrigger: trigger,
		}
	}

	// TODO as filter chips or select field in same line as text field?
	operators := []*widget.FilterChip{
		{
			Type:      widget.FilterChipTypeRadio,
			Label:     widget.T("Contains"),
			Name:      "Operator",
			Value:     textOperatorValueContains.String(),
			IsChecked: textOperatorValueContains.Equals(value.Operator),
			HTMXAttrs: attrsFn("change"),
		},
		{
			Type:      widget.FilterChipTypeRadio,
			Label:     widget.T("Starts with"),
			Name:      "Operator",
			Value:     textOperatorValueStartsWith.String(),
			IsChecked: textOperatorValueStartsWith.Equals(value.Operator),
			HTMXAttrs: attrsFn("change"),
		},
		{
			Type:      widget.FilterChipTypeRadio,
			Label:     widget.T("Equals"),
			Name:      "Operator",
			Value:     operatorValueEquals.String(),
			IsChecked: operatorValueEquals.Equals(value.Operator),
			HTMXAttrs: attrsFn("change"),
		},
		// TODO `doesn't contain`, etc.
	}

	field := &widget.TextField{
		Widget: widget.Widget[widget.TextField]{
			ID: containerID + "-value",
		},
		// see fieldByProperty for saveNow, which also triggers when the modal gets closed before the
		// delay
		HTMXAttrs:    attrsFn("input delay:1000ms, saveNow"),
		Label:        widget.Tu(autil.PropertyLabel(propertyx)),
		Name:         "Value",
		Type:         "text",
		DefaultValue: value.Value,
	}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: containerID,
		},
		GapY: true,
		Child: []widget.IWidget{
			field,
			&widget.Container{
				Gap:   true,
				Child: qq.withStableIDs(containerID, operators),
			},
		},
	}
}

func (qq *ListFilterPropertiesPartial) renderNumberMoneyDateFilter(propertyx *enttenant.Property, value PropertyFilterValue, currentDirID string) widget.IWidget {
	if value.Operator == "" {
		value.Operator = operatorValueEquals.String()
	}

	containerID := fmt.Sprintf("propertyFilter-%d", propertyx.ID)

	attrsFn := func(trigger string) widget.HTMXAttrs {
		return widget.HTMXAttrs{
			HxPost:    qq.actions.UpdatePropertyFilterCmd.Endpoint(),
			HxVals:    util.JSON(qq.actions.UpdatePropertyFilterCmd.Data(currentDirID, propertyx.ID)),
			HxSwap:    "none",
			HxSync:    qq.actions.FiltersDialog.HxSync(),
			HxInclude: fmt.Sprintf("#%s input", containerID),
			HxTrigger: trigger,
		}
	}
	includeBetween := propertyx.Type == fieldtype.Date
	operators := qq.operatorRadioGroup(value, attrsFn, includeBetween)

	fieldType := ""
	fieldStep := ""
	inputMode := ""

	switch propertyx.Type {
	case fieldtype.Number:
		fieldType = "number"
		fieldStep = "1"
	case fieldtype.Money:
		fieldType = amountFieldType
		inputMode = "decimal"
	case fieldtype.Date:
		fieldType = "date"
	default:
		panic(fmt.Errorf("unsupported property type: %s", propertyx.Type))
	}

	var field widget.IWidget
	if propertyx.Type == fieldtype.Date && operatorValueBetween.Equals(value.Operator) {
		startValue := ""
		endValue := ""
		if value.Value != "" {
			parts := strings.SplitN(value.Value, ",", 2)
			startValue = parts[0]
			if len(parts) > 1 {
				endValue = parts[1]
			}
		}
		field = &widget.Row{
			Wrap: true,
			Children: []widget.IWidget{
				&widget.TextField{
					Widget: widget.Widget[widget.TextField]{
						ID: containerID + "-start",
					},
					HTMXAttrs:    attrsFn("change"),
					Label:        widget.T("Start"),
					Name:         "ValueStart",
					Type:         fieldType,
					DefaultValue: startValue,
				},
				&widget.TextField{
					Widget: widget.Widget[widget.TextField]{
						ID: containerID + "-end",
					},
					HTMXAttrs:    attrsFn("change"),
					Label:        widget.T("End"),
					Name:         "ValueEnd",
					Type:         fieldType,
					DefaultValue: endValue,
				},
			},
		}
	} else {
		field = &widget.TextField{
			Widget: widget.Widget[widget.TextField]{
				ID: containerID + "-value",
			},
			HTMXAttrs:    attrsFn("input delay:1000ms, saveNow"),
			Label:        widget.Tu(autil.PropertyLabel(propertyx)),
			Name:         "Value",
			Type:         fieldType,
			Step:         fieldStep,
			InputMode:    inputMode,
			DefaultValue: value.Value,
		}
	}

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: containerID,
		},
		GapY: true,
		Child: []widget.IWidget{
			field,
			&widget.Container{
				Gap:   true,
				Child: qq.withStableIDs(containerID, operators),
			},
		},
	}
}

// withStableIDs lets the options of a field survive the reload of the filters, see
// FiltersDialog.HxSync.
func (qq *ListFilterPropertiesPartial) withStableIDs(
	containerID string,
	options []*widget.FilterChip,
) []*widget.FilterChip {
	for _, option := range options {
		option.ID = containerID + "-" + option.Name + "-" + option.Value
	}
	return options
}

func (qq *ListFilterPropertiesPartial) operatorRadioGroup(value PropertyFilterValue, attrsFn func(string) widget.HTMXAttrs, isDate bool) []*widget.FilterChip {
	greaterLabel, lessLabel := widget.T("Greater than"), widget.T("Less than")
	if isDate {
		greaterLabel, lessLabel = widget.T("After"), widget.T("Before")
	}
	operators := []*widget.FilterChip{
		{
			Type:      widget.FilterChipTypeRadio,
			Label:     widget.T("Equals"),
			Name:      "Operator",
			Value:     operatorValueEquals.String(),
			IsChecked: operatorValueEquals.Equals(value.Operator),
			HTMXAttrs: attrsFn("change"),
		},
		{
			Type:      widget.FilterChipTypeRadio,
			Label:     greaterLabel,
			Name:      "Operator",
			Value:     operatorValueGreaterThan.String(),
			IsChecked: operatorValueGreaterThan.Equals(value.Operator),
			HTMXAttrs: attrsFn("change"),
		},
		{
			Type:      widget.FilterChipTypeRadio,
			Label:     lessLabel,
			Name:      "Operator",
			Value:     operatorValueLessThan.String(),
			IsChecked: operatorValueLessThan.Equals(value.Operator),
			HTMXAttrs: attrsFn("change"),
		},
	}

	if isDate {
		operators = append(operators, &widget.FilterChip{
			Type:      widget.FilterChipTypeRadio,
			Label:     widget.T("Between"),
			Name:      "Operator",
			Value:     operatorValueBetween.String(),
			IsChecked: operatorValueBetween.Equals(value.Operator),
			HTMXAttrs: attrsFn("change"),
		})
	}

	return operators
}

func (qq *ListFilterPropertiesPartial) renderCheckboxFilter(propertyx *enttenant.Property, value PropertyFilterValue, currentDirID string) widget.IWidget {
	if value.Operator == "" {
		value.Operator = checkboxOperatorValueIsChecked.String()
	}

	containerID := fmt.Sprintf("propertyFilter-%d", propertyx.ID)

	attrsFn := func(trigger string) widget.HTMXAttrs {
		return widget.HTMXAttrs{
			HxPost:    qq.actions.UpdatePropertyFilterCmd.Endpoint(),
			HxVals:    util.JSON(qq.actions.UpdatePropertyFilterCmd.Data(currentDirID, propertyx.ID)),
			HxSwap:    "none",
			HxSync:    qq.actions.FiltersDialog.HxSync(),
			HxInclude: fmt.Sprintf("#%s input", containerID),
			HxTrigger: trigger,
		}
	}

	// TODO as filter chips or select field in same line as text field?
	operators := []*widget.FilterChip{
		{
			Type:  widget.FilterChipTypeRadio,
			Label: widget.Tf("«%s» is checked", propertyx.Name),
			Name:  "Value",
			// Value:     checkboxOperatorValueIsChecked.String(),
			// IsChecked: checkboxOperatorValueIsChecked.Equals(value.Operator),
			Value:     "true", // TODO or 1?
			IsChecked: value.Value == "true",
			HTMXAttrs: attrsFn("change"),
		},
		{
			Type:  widget.FilterChipTypeRadio,
			Label: widget.Tf("«%s» is not checked", propertyx.Name),
			Name:  "Value",
			// Value:     checkboxOperatorValueIsNotChecked.String(),
			// IsChecked: checkboxOperatorValueIsNotChecked.Equals(value.Operator),
			Value:     "false", // TODO or 0?
			IsChecked: value.Value == "false",
			HTMXAttrs: attrsFn("change"),
		},
	}

	/*
		field := &wx.TextField{
			Name:         "Value",
			Type:         "hidden",
			DefaultValue: value.Value,
		}
	*/

	return &widget.Container{
		Widget: widget.Widget[widget.Container]{
			ID: containerID,
		},
		GapY: true,
		Child: []widget.IWidget{
			// field,
			&widget.Container{
				Gap:   true,
				Child: qq.withStableIDs(containerID, operators),
			},
		},
	}
}

func (qq *ListFilterPropertiesPartial) id() string {
	return "listFilterProperties"
}
