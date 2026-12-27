package dashboard

type SetSSOUserCreationCmdData struct {
	EmailDomains string `validate:"required" form_attrs:"autofocus" form_supporting_text:"Separate multiple domains with commas"`
}
