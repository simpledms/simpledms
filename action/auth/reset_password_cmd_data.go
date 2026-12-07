package auth

type ResetPasswordCmdData struct {
	Email string `validate:"required,email"`
}
