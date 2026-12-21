package auth

type SSOSignInCmdData struct {
	Email string `validate:"required,email" form_attrs:"autofocus"`
}
