package auth

type AdminPasskeyRecoveryCmdData struct {
	Email string `validate:"required,email"`
}
