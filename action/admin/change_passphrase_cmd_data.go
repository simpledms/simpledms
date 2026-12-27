package admin

type ChangePassphraseCmdData struct {
	// empty if no passphrase is set, see SetPassphraseFormData
	CurrentPassphrase    string `form_attr_type:"password" form_attrs:"autofocus"`
	NewPassphrase        string `validate:"required" form_attr_type:"password"`
	ConfirmNewPassphrase string `validate:"required" form_attr_type:"password"`
}
