package auth

type SignInCmdData struct {
	Email    string `validate:"required,email" form_attrs:"autofocus"`
	Password string `validate:"required" form_attr_type:"password"`
	// TODO show to user how long it would be valid (x hours or if session ends, whatever comes first) or sign out
	TemporarySession bool
}
