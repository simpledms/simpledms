package property

import (
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
)

type CreatePropertyCmdData struct {
	Name string              `validate:"required"`
	Type fieldtype.FieldType `validate:"required"`
	Unit string              // TODO show only for Types where it makes sense
}
