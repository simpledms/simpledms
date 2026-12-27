package admin

// SetPassphraseFormData is the form of ChangePassphraseCmd as long as there is no passphrase.
type SetPassphraseFormData struct {
	NewPassphrase        string `validate:"required" form_attr_type:"password" form_attrs:"autofocus"`
	ConfirmNewPassphrase string `validate:"required" form_attr_type:"password"`
}
