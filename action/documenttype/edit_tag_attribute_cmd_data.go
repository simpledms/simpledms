package documenttype

type EditTagAttributeCmdData struct {
	ID           int64  `form_attr_type:"hidden"`
	NewName      string `validate:"required"`
	IsNameGiving bool
}
