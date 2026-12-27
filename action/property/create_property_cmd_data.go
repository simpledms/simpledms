package property

import (
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
)

type CreatePropertyCmdData struct {
	Name string              `validate:"required"`
	Type fieldtype.FieldType `validate:"required"`
	Unit string              `form_supporting_text:"For numbers and amounts, for example km or CHF"`
}
