package dashboard

type CreateWebDAVCredentialCmdData struct {
	Destination       string `validate:"required" form_required_message:"Please select a Space."`
	Label             string `validate:"required"`
	SecretLength      *int   `json:",omitempty" validate:"omitempty,min=12,max=43"`
	CompatibilityMode bool   `json:",omitempty"`
	CanUploadToInbox  bool   `json:",omitempty"`
	CanReadInbox      bool   `json:",omitempty"`
	CanReadFiles      bool   `json:",omitempty"`
}
