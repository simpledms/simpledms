package inbox

type AssignFileCmdData struct {
	DestDirID string `form_attr_type:"hidden"`
	FileID    string `form_attr_type:"hidden"`
	Filename  string `form_attrs:"autofocus"`
}
