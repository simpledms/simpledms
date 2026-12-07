package documenttype

type AddPropertyAttributeCmdData struct {
	DocumentTypeID int64 `validate:"required" form_attr_type:"hidden"`
}
