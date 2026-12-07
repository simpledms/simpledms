package auth

type SetInitialPasswordCmdData struct {
	NewPassword     string `validate:"required" form_attr_type:"password"`
	ConfirmPassword string `validate:"required" form_attr_type:"password"` // eqfield=NewPassword was removed
}
