package library

import (
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
)

type BuiltinTag struct {
	Key      string
	Name     string
	Type     tagtype.TagType
	GroupKey string
	Color    string
	Icon     string
}
