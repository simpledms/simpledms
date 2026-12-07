package auth

type PasskeyRecoveryCodesDialogData struct {
	Token string `validate:"required"`
}
