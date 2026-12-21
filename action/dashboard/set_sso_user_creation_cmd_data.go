package dashboard

type SetSSOUserCreationCmdData struct {
	EmailDomains string `validate:"required" form_attrs:"autofocus,placeholder=example.com"`
}
