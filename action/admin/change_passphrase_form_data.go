package admin

// ChangePassphraseFormData is the form of ChangePassphraseCmd if there is a passphrase.
type ChangePassphraseFormData struct {
	CurrentPassphrase    string `validate:"required" form_attr_type:"password" form_attrs:"autofocus"`
	NewPassphrase        string `validate:"required" form_attr_type:"password"`
	ConfirmNewPassphrase string `validate:"required" form_attr_type:"password"`
}
