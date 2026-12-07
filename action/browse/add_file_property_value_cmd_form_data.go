package browse

import (
	"github.com/simpledms/simpledms/util/timex"
)

type AddFilePropertyValueCmdFormData struct {
	AddFilePropertyValueCmdData `structs:",flatten"`
	TextValue                   string
	NumberValue                 int
	MoneyValue                  float64
	CheckboxValue               bool
	DateValue                   timex.Date
}
