package browse

import (
	"github.com/simpledms/simpledms/db/enttenant"
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
	propertymodel "github.com/simpledms/simpledms/model/tenant/property"
)

// filePropertyValues are the inputs of a field as they were typed. Only one of them is sent.
type filePropertyValues struct {
	TextValue     string
	NumberValue   string
	MoneyValue    string
	CheckboxValue bool
	DateValue     string
}

// value reads the input that belongs to the type of the field.
func (qq filePropertyValues) value(
	propertyx *enttenant.Property,
) (propertymodel.FilePropertyValue, error) {
	switch propertyx.Type {
	case fieldtype.Number:
		return filePropertyValueFromInput(propertyx, qq.NumberValue)
	case fieldtype.Money:
		return filePropertyValueFromInput(propertyx, qq.MoneyValue)
	case fieldtype.Date:
		return filePropertyValueFromInput(propertyx, qq.DateValue)
	case fieldtype.Checkbox:
		return propertymodel.NewCheckboxFilePropertyValue(qq.CheckboxValue), nil
	default:
		return filePropertyValueFromInput(propertyx, qq.TextValue)
	}
}
