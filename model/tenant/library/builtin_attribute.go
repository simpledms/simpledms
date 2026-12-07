package library

import (
	"github.com/simpledms/simpledms/model/main/common/attributetype"
)

type BuiltinAttribute struct {
	Name         string
	Type         attributetype.AttributeType
	FieldKey     string
	TagKey       string
	IsRequired   bool
	IsNameGiving bool
}
