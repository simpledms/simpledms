package browse

import (
	"slices"
	"strings"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/common"
	wx "github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant/property"
	"github.com/simpledms/simpledms/ui/uix/event"
	"github.com/simpledms/simpledms/util/actionx"
	"github.com/simpledms/simpledms/util/httpx"
	"github.com/simpledms/simpledms/util/timex"
)

type UpdatePropertyFilterCmd struct {
	infra   *common.Infra
	actions *Actions
	*actionx.Config
}

func NewUpdatePropertyFilterCmd(infra *common.Infra, actions *Actions) *UpdatePropertyFilterCmd {
	config := actionx.NewConfig(
		actions.Route("update-property-filter-cmd"),
		false,
	)
	return &UpdatePropertyFilterCmd{
		infra:   infra,
		actions: actions,
		Config:  config,
	}
}

func (qq *UpdatePropertyFilterCmd) Data(
	currentDirID string,
	propertyID int64,
	// operator, value string,
) *UpdatePropertyFilterCmdData {
	return &UpdatePropertyFilterCmdData{
		CurrentDirID: currentDirID,
		PropertyID:   propertyID,
		// Operator:     operator,
		// Value:        value,
	}
}

func (qq *UpdatePropertyFilterCmd) Handler(rw httpx.ResponseWriter, req *httpx.Request, ctx ctxx.Context) error {
	data, err := autil.FormData[UpdatePropertyFilterCmdFormData](rw, req, ctx)
	if err != nil {
		return err
	}

	propertyx, err := ctx.SpaceCtx().Space.QueryProperties().
		Where(property.ID(data.PropertyID)).Only(ctx)
	if err != nil {
		return err
	}
	for _, raw := range []string{data.Value, data.ValueStart, data.ValueEnd} {
		if raw == "" {
			continue
		}
		if _, err := filePropertyValueFromInput(propertyx, raw); err != nil {
			return err
		}
	}

	state := listDirStateX(rw, req, ctx)

	var valuex PropertyFilterValue
	index := slices.IndexFunc(state.PropertyValues, func(valuex PropertyFilterValue) bool {
		return data.PropertyID == valuex.PropertyID
	})
	if index == -1 {
		valuex = PropertyFilterValue{
			PropertyID: data.PropertyID,
			Operator:   data.Operator, // TODO? is this case even possible or is it always initialized?
		}
		state.PropertyValues = append(state.PropertyValues, valuex)
		index = len(state.PropertyValues) - 1
	} else {
		valuex = state.PropertyValues[index]
	}

	valuex.Operator = data.Operator
	if data.Operator == operatorValueBetween.String() {
		valuex.Value = strings.TrimSuffix(data.ValueStart+","+data.ValueEnd, ",")
		if data.ValueStart != "" && data.ValueEnd != "" {
			startDate, err := timex.ParseDate(data.ValueStart)
			if err == nil {
				endDate, err := timex.ParseDate(data.ValueEnd)
				if err == nil && endDate.Before(startDate.Time) {
					rw.AddRenderables(wx.NewSnackbarf("End date is before the start date.").SetIsError(true))
					return nil
				}
			}
		}
	} else {
		valuex.Value = data.Value
	}

	state.PropertyValues[index] = valuex

	rw.Header().Set(
		"HX-Replace-Url", filteredBrowseLocation(req, ctx, state, data.CurrentDirID),
	)
	rw.Header().Set("HX-Trigger-After-Swap", event.PropertyFilterChanged.String())

	return nil
}
