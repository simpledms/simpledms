package dashboard

// ClientSecret is always required, so that nobody can send the stored one to another issuer.
type SaveSSOConnectionCmdData struct {
	Issuer       string `validate:"required" form_attrs:"autofocus"`
	ClientID     string `validate:"required"`
	ClientSecret string `validate:"required" form_attr_type:"password"`
}
