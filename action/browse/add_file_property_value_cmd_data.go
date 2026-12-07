package browse

type AddFilePropertyValueCmdData struct {
	FileID     string `form_attr_type:"hidden" validate:"required"`
	PropertyID int64  `form_attr_type:"hidden" validate:"required"`
}
