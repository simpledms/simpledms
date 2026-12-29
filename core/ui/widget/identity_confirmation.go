package widget

// IdentityConfirmation asks for the proof of identity that the containing form needs: the password,
// or a passkey, which the browser asks for on every submission.
type IdentityConfirmation struct {
	Widget[IdentityConfirmation]

	Name string
	// Email names the account for password managers. Without it, they put it into the text field
	// before the password.
	Email         string
	PasswordLabel *Text // not used with IsPasskey

	IsPasskey            bool
	IsBackupCodeAccepted bool // only with IsPasskey

	// If NeededIfField is set, the form needs the proof only while that field has this value.
	NeededIfField string
	NeededIfValue string

	backupCodeButton *Button
}

func (qq *IdentityConfirmation) PasswordField() *TextField {
	return &TextField{
		Label:        qq.PasswordLabel,
		Name:         qq.Name,
		Type:         "password",
		Autocomplete: "current-password",
		IsRequired:   true,
		HasAutofocus: true,
	}
}

func (qq *IdentityConfirmation) PasskeyHint() *Text {
	return T("When you continue, confirm with your passkey.")
}

// BackupCodeButton is for users who do not have their passkey at hand.
func (qq *IdentityConfirmation) BackupCodeButton() *Button {
	if qq.backupCodeButton == nil {
		qq.backupCodeButton = &Button{
			Type:      "button",
			Label:     T("Use a backup code instead"),
			StyleType: ButtonStyleTypeText,
		}
	}
	return qq.backupCodeButton
}

func (qq *IdentityConfirmation) BackupCodeField() *TextField {
	return &TextField{
		Label:        T("Backup code"),
		Type:         "text",
		Autocomplete: "off",
	}
}
