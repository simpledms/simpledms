package tagging

type EditTagCmdData struct {
	// necessary for response (isChecked)
	TagID int64  `validate:"required" form_attr_type:"hidden"`
	Name  string `validate:"required" form_attrs:"autofocus"`
}
