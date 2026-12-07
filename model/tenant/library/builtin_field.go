package library

import (
	"github.com/simpledms/simpledms/model/main/common/fieldtype"
)

type BuiltinField struct {
	Key  string
	Name string
	Type fieldtype.FieldType
	Unit string
}
