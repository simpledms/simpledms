package partial

import (
	"github.com/simpledms/simpledms/core/ui/widget"
	"github.com/simpledms/simpledms/model/main/common/timezone"
)

// NewTimeZoneField keeps an empty selection distinct from an explicit override.
func NewTimeZoneField(selected string) *widget.SelectField {
	field := &widget.SelectField{
		Widget:       widget.Widget[widget.SelectField]{ID: "organizationTimeZone"},
		Name:         "TimeZone",
		Label:        widget.T("Time zone"),
		DefaultValue: selected,
		Options:      []*widget.SelectOption{{Value: "", Label: widget.T("Use country default")}},
	}
	for _, name := range timezone.Names() {
		field.Options = append(field.Options, &widget.SelectOption{Value: name, Label: widget.Tu(name)})
	}
	return field
}
