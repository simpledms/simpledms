package tagging

import (
	"github.com/simpledms/simpledms/model/tenant/tagging/tagtype"
)

type CreateTagCmdData struct {
	GroupTagID int64           `form_attr_type:"hidden"`
	Name       string          `validate:"required" form_attrs:"autofocus"`
	Type       tagtype.TagType `validate:"required"` // `schema:"default:Base"`
	// IsGroup     bool
	// IsComposed  bool
	// Color    string
	// Icon     string
	// Weight   int
	// AttributeName   string
}
