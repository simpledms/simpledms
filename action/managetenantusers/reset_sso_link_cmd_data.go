package managetenantusers

type ResetSSOLinkCmdData struct {
	UserID string `validate:"required" form_attr_type:"hidden"`
}
