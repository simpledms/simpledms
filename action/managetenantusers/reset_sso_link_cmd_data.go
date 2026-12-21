package managetenantusers

type ResetSSOLinkCmdData struct {
	UserID string `validate:"required"`
}
