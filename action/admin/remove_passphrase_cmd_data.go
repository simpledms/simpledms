package admin

type RemovePassphraseCmdData struct {
	CurrentPassphrase string `validate:"required" form_attr_type:"password"`
}
