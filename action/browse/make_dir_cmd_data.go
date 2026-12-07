package browse

type MakeDirCmdData struct {
	ParentDirID string `validate:"required" form_attr_type:"hidden"`
	FolderName  string `validate:"required" form_attrs:"autofocus"`
}
