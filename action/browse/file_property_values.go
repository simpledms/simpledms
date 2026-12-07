package browse

import (
	"github.com/simpledms/simpledms/util/timex"
)

type filePropertyValues struct {
	TextValue     string
	NumberValue   int
	MoneyValue    float64
	CheckboxValue bool
	DateValue     timex.Date
}
