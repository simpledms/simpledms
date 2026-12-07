package auth

type DeletePasskeyCmdData struct {
	PasskeyID string `validate:"required"`
}
