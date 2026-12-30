package browse

type RenameFileCmdData struct {
	FileID  string `validate:"required" form_attr_type:"hidden"`
	NewName string `validate:"required" form_attrs:"autofocus"`
}
