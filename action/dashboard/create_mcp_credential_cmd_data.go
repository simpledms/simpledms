package dashboard

type CreateMCPCredentialCmdData struct {
	Destination string `validate:"required" form_required_message:"Please select a Space."`
	Label       string `validate:"required,max=100"`
	AllowWrites bool   `json:",omitempty"`
}
