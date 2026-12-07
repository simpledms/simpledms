package auth

type ChangePasswordCmdData struct {
	CurrentOrTemporaryPassword string `validate:"required" form_attr_type:"password"`
	NewPassword                string `validate:"required" form_attr_type:"password"`
	ConfirmPassword            string `validate:"required" form_attr_type:"password"`
}
