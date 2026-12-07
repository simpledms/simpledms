package auth

type PasskeyRecoverySignInCmdData struct {
	Email            string `validate:"required,email" form_attrs:"autofocus"`
	BackupCode       string `validate:"required" form_attr_type:"password"`
	TemporarySession bool
}
