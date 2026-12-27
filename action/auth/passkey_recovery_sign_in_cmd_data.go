package auth

type PasskeyRecoverySignInCmdData struct {
	Email            string `validate:"required,email" form_attrs:"autofocus"`
	BackupCode       string `validate:"required" form_attr_type:"password"`
	TemporarySession bool   `form_supporting_text:"You are signed out when you close the browser, after 12 hours at the latest. MCP credentials are not available."`
}
