package documenttype

type CreateAttributeCmdFormData struct {
	CreateAttributeCmdData `structs:",flatten"`
	Name                   string `validate:"required" form_attrs:"autofocus"`
	TagID                  int64  `validate:"required" form_required_message:"Please select a tag group." structs:"-"`
	IsNameGiving           bool
}
