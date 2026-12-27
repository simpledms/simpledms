package util

import (
	"net/http"
	"reflect"

	"github.com/go-playground/validator/v10"

	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/util/e"
)

// newFormValidationError names the invalid field and its rule. Fields without a label, such as
// the selection of a list, explain themselves with the struct tag `form_required_message`; add
// these messages to i18n/template_messages.go.
func newFormValidationError(dataType reflect.Type, fieldErr validator.FieldError) *e.HTTPError {
	field, isFound := dataType.FieldByName(fieldErr.StructField())
	if !isFound || field.Tag.Get("form_attr_type") == "hidden" {
		return e.NewHTTPErrorf(http.StatusBadRequest, "Form validation failed.")
	}

	label := widget.T(widget.LabelFromIdentifier(field.Name))
	switch fieldErr.Tag() {
	case "required":
		if message := field.Tag.Get("form_required_message"); message != "" {
			return e.NewHTTPErrorf(http.StatusBadRequest, message)
		}
		return e.NewHTTPErrorf(http.StatusBadRequest, "«%s» is required.", label)
	case "email":
		return e.NewHTTPErrorf(http.StatusBadRequest, "Please enter a valid email address.")
	case "min":
		if fieldErr.Kind() != reflect.String {
			return e.NewHTTPErrorf(
				http.StatusBadRequest, "«%s» must be at least %s.", label, fieldErr.Param(),
			)
		}
	case "max":
		if fieldErr.Kind() == reflect.String {
			return e.NewHTTPErrorf(
				http.StatusBadRequest,
				"«%s» can have at most %s characters.",
				label,
				fieldErr.Param(),
			)
		}
		return e.NewHTTPErrorf(
			http.StatusBadRequest, "«%s» must be at most %s.", label, fieldErr.Param(),
		)
	}
	return e.NewHTTPErrorf(http.StatusBadRequest, "«%s» is invalid.", label)
}
