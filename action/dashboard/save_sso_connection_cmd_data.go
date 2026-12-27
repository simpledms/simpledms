package dashboard

// ClientSecret is always required, so that nobody can send the stored one to another issuer.
type SaveSSOConnectionCmdData struct {
	Issuer       string `validate:"required" form_attrs:"autofocus" form_supporting_text:"Address of the identity provider that starts with https://, for example https://login.example.com"`
	ClientID     string `validate:"required"`
	ClientSecret string `validate:"required" form_attr_type:"password" form_supporting_text:"Must be entered again for every change"`
}
