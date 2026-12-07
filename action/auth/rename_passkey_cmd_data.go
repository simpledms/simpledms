package auth

type RenamePasskeyCmdData struct {
	PasskeyID string `validate:"required" form_attr_type:"hidden"`
	Name      string `validate:"required" form_attrs:"autofocus"`
}
