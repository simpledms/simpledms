package admin

type ChangePassphraseCmdData struct {
	CurrentPassphrase    string // empty if no passphrase is set
	NewPassphrase        string `validate:"required" form_attr_type:"password"`
	ConfirmNewPassphrase string `validate:"required" form_attr_type:"password"`
}
