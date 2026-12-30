package browse

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	autil "github.com/simpledms/simpledms/action/util"
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/ctxx"
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	propertymodel "github.com/simpledms/simpledms/model/tenant/property"
	"github.com/simpledms/simpledms/ui/uix/route"
	"github.com/simpledms/simpledms/util/e"
	"github.com/simpledms/simpledms/util/httpx"
	"github.com/simpledms/simpledms/util/timex"
)

// filteredBrowseLocation returns the URL of the file list with the changed state. It keeps an open
// file, whose URL the browser reports as current URL.
func filteredBrowseLocation(
	req *httpx.Request,
	ctx ctxx.Context,
	state *ListDirPartialState,
	currentDirID string,
) string {
	tenantID := ctx.TenantCtx().TenantID
	spaceID := ctx.SpaceCtx().SpaceID
	if current, err := url.Parse(req.Header.Get("HX-Current-URL")); err == nil {
		if _, selectedFileID, found := strings.Cut(current.Path, "/file/"); found {
			return route.BrowseFileWithState(state)(tenantID, spaceID, currentDirID, selectedFileID)
		}
	}
	return route.BrowseWithState(state)(tenantID, spaceID, currentDirID)
}

// amountFieldType is no number field, because browsers drop the separators that they don't expect in
// numbers: 12,5 would become 125.
const amountFieldType = "text"

// fieldByProperty returns the field of a property. The event saveNow of navigation_rail.js skips
// the delay when the user leaves the field.
func fieldByProperty(
	propertyx *enttenant.Property,
	nilableAssignment *enttenant.FilePropertyAssignment,
	htmxAttrsFn func(string) widget.HTMXAttrs,
) (widget.IWidget, bool) {
	fieldID := filePropertyFieldID(propertyx.ID)
	defaultValue := ""

	switch propertyx.Type {
	case fieldtype.Text:
		if nilableAssignment != nil {
			defaultValue = nilableAssignment.TextValue
		}
		return &widget.TextField{
			Widget: widget.Widget[widget.TextField]{
				ID: fieldID,
			},
			Label:        widget.Tu(autil.PropertyLabel(propertyx)),
			Name:         "TextValue",
			Type:         "text",
			DefaultValue: defaultValue,
			HTMXAttrs:    htmxAttrsFn("input delay:1000ms, saveNow"),
		}, true
	case fieldtype.Number:
		if nilableAssignment != nil {
			defaultValue = fmt.Sprintf("%d", nilableAssignment.NumberValue)
		}
		return &widget.TextField{
			Widget: widget.Widget[widget.TextField]{
				ID: fieldID,
			},
			Label:        widget.Tu(autil.PropertyLabel(propertyx)),
			Name:         "NumberValue",
			Type:         "number",
			DefaultValue: defaultValue,
			// `change` event doesn't work because a change is triggered all the time a user uses arrow increase/decrease
			HTMXAttrs: htmxAttrsFn("input delay:1000ms, saveNow"),
		}, true
	case fieldtype.Money:
		if nilableAssignment != nil {
			val := float64(nilableAssignment.NumberValue) / 100.0
			defaultValue = fmt.Sprintf("%.2f", val)
		}
		return &widget.TextField{
			Widget: widget.Widget[widget.TextField]{
				ID: fieldID,
			},
			Label:        widget.Tu(autil.PropertyLabel(propertyx)),
			Name:         "MoneyValue",
			Type:         amountFieldType,
			InputMode:    "decimal",
			DefaultValue: defaultValue,
			HTMXAttrs:    htmxAttrsFn("input delay:1000ms, saveNow"),
		}, true
	case fieldtype.Date:
		if nilableAssignment != nil && !nilableAssignment.DateValue.IsZero() {
			defaultValue = nilableAssignment.DateValue.Format("2006-01-02")
		}
		return &widget.TextField{
			Widget: widget.Widget[widget.TextField]{
				ID: fieldID,
			},
			Label:        widget.Tu(autil.PropertyLabel(propertyx)),
			Name:         "DateValue",
			Type:         "date",
			Max:          "9999-12-31", // otherwise, browsers offer six digits for the year
			DefaultValue: defaultValue,
			// short delay because going quickly up and down on day or month or
			// year triggers change event;
			// 30.01.2026: increased delay because 250ms was to short when
			// year gets modified manually and focus is lost on update
			HTMXAttrs: htmxAttrsFn("change delay:1000ms, saveNow"),
		}, true
	case fieldtype.Checkbox:
		// TODO cannot handle nil value; is this okay?
		isChecked := false
		if nilableAssignment != nil {
			isChecked = nilableAssignment.BoolValue
		}
		return &widget.Checkbox{
			Label:     widget.Tu(autil.PropertyLabel(propertyx)),
			Name:      "CheckboxValue",
			IsChecked: isChecked,
			HTMXAttrs: htmxAttrsFn("change"),
		}, true
	}
	return nil, false
}

// isFilePropertyCleared reports whether the user emptied an input that has no empty value.
// Decoding turns the missing number into zero, which would be saved as an actual value.
func isFilePropertyCleared(propertyType fieldtype.FieldType, form url.Values) bool {
	switch propertyType {
	case fieldtype.Number:
		return form.Get("NumberValue") == ""
	case fieldtype.Money:
		return form.Get("MoneyValue") == ""
	case fieldtype.Date:
		return form.Get("DateValue") == ""
	default:
		return false
	}
}

// filePropertyValueFromInput reads a value as it was typed. The fields save themselves without the
// browser's validation, so the message names the field.
func filePropertyValueFromInput(
	propertyx *enttenant.Property,
	raw string,
) (propertymodel.FilePropertyValue, error) {
	switch propertyx.Type {
	case fieldtype.Text:
		return propertymodel.NewTextFilePropertyValue(raw), nil
	case fieldtype.Number:
		// A number that is out of range becomes the largest possible one, which the model refuses.
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return propertymodel.FilePropertyValue{}, e.NewHTTPErrorf(
				http.StatusBadRequest, "«%s» must be a whole number.", propertyx.Name,
			)
		}
		return propertymodel.NewNumberFilePropertyValue(value)
	case fieldtype.Money:
		hundredths, isAmount := propertymodel.ParseAmount(raw)
		if !isAmount {
			return propertymodel.FilePropertyValue{}, e.NewHTTPErrorf(
				http.StatusBadRequest, "«%s» must be an amount with at most two decimals.", propertyx.Name,
			)
		}
		return propertymodel.NewMoneyFilePropertyValue(hundredths)
	case fieldtype.Date:
		value, err := timex.ParseDate(raw)
		if err != nil {
			return propertymodel.FilePropertyValue{}, e.NewHTTPErrorf(
				http.StatusBadRequest, "«%s» must be a valid date.", propertyx.Name,
			)
		}
		// Browsers send the year 26 when somebody types only the last two digits of 2026.
		if value.Year() < 1000 {
			return propertymodel.FilePropertyValue{}, e.NewHTTPErrorf(
				http.StatusBadRequest, "«%s» needs a year with four digits.", propertyx.Name,
			)
		}
		return propertymodel.NewDateFilePropertyValue(value)
	case fieldtype.Checkbox:
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return propertymodel.FilePropertyValue{}, err
		}
		return propertymodel.NewCheckboxFilePropertyValue(value), nil
	default:
		return propertymodel.FilePropertyValue{}, e.NewHTTPErrorf(
			http.StatusBadRequest, "Unsupported field type.",
		)
	}
}
