package browse

type RenameFileCmdData struct {
	FileID      string `validate:"required" form_attr_type:"hidden"`
	NewFilename string `validate:"required" form_attrs:"autofocus"`
}
