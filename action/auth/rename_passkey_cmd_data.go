package auth

type RenamePasskeyCmdData struct {
	PasskeyID string `validate:"required" form_attr_type:"hidden"`
	Name      string `validate:"required,max=100" form_attrs:"autofocus"`
}
