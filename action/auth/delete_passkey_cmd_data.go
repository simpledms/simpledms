package auth

type DeletePasskeyCmdData struct {
	PasskeyID string `validate:"required" form_attr_type:"hidden"`
}
