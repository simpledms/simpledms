package browse

import (
	"github.com/simpledms/simpledms/util/timex"
)

// necessary to make request with hx-include="this" working; if just one struct is used, hx-vals
// contains all empty values and TextValue gets overwritten by empty value from hx-vals
type SetFilePropertyCmdFormData struct {
	SetFilePropertyCmdData `structs:",flatten"`
	// Value      string // TODO parse or multiple values like in db (text_value, number_value, etc.) how to handle Money then?
	TextValue     string
	NumberValue   int
	MoneyValue    float64
	CheckboxValue bool
	DateValue     timex.Date
}
