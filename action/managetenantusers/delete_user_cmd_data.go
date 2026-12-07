package managetenantusers

type DeleteUserCmdData struct {
	UserID string `validate:"required"`
}
