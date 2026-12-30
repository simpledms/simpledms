package auth

type DeletePasskeyCmdData struct {
	PasskeyID string `validate:"required" form_attr_type:"hidden"`
	// The dialog shows what is deleted.
	PasskeyName   string `form_attr_type:"hidden"`
	IsLastPasskey bool   `form_attr_type:"hidden"`
}
