package admin

type ChangePassphraseCmdData struct {
	// FIXME show warning in form, that all data lost if passphrase gets lots
	//	     just add a description field to form? would allow to place descriptions anywhere in form...
	CurrentPassphrase    string `form_attr_type:"password"` // can be empty string
	NewPassphrase        string `validate:"required" form_attr_type:"password"`
	ConfirmNewPassphrase string `validate:"required" form_attr_type:"password"`
}
