package auth

type SetInitialPasswordCmdData struct {
	NewPassword     string `validate:"required" form_attr_type:"password" form_supporting_text:"At least 12 characters"`
	ConfirmPassword string `validate:"required" form_attr_type:"password"` // eqfield=NewPassword was removed
}
