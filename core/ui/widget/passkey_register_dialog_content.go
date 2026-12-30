package widget

// TODO refactor to use standard widgets
type PasskeyRegisterDialogContent struct {
	Widget[PasskeyRegisterDialogContent]

	DialogID           string
	ConfirmationFields []IWidget
	// HasBackupCodes warns that the registration replaces them.
	HasBackupCodes bool
}

func (qq *PasskeyRegisterDialogContent) NameFieldName() string {
	return "passkey_name"
}

func (qq *PasskeyRegisterDialogContent) FormID() string {
	return qq.GetID() + "-form"
}

func (qq *PasskeyRegisterDialogContent) NameFieldID() string {
	return qq.GetID() + "-name"
}

func (qq *PasskeyRegisterDialogContent) ErrorID() string {
	return qq.GetID() + "-error"
}

func (qq *PasskeyRegisterDialogContent) Form() *Form {
	children := []IWidget{
		qq.DescriptionParagraph(),
		qq.NameField(),
	}
	children = append(children, qq.ConfirmationFields...)
	children = append(
		children,
		qq.PasswordDisabledNoticeParagraph(),
		qq.RecoveryCodesNoticeParagraph(),
		qq.ErrorParagraph(),
	)
	return &Form{
		Widget: Widget[Form]{
			ID: qq.FormID(),
		},
		// The script of the template submits the form. Boosted, it would also load the page behind the
		// dialog, which closes the dialog before the user reads an error.
		HTMXAttrs: HTMXAttrs{HxBoost: "false"},
		Children:  children,
	}
}

func (qq *PasskeyRegisterDialogContent) Description() *Text {
	return T("Give this passkey an optional name so you can recognize it later.")
}

func (qq *PasskeyRegisterDialogContent) RecoveryCodesNotice() *Text {
	if qq.HasBackupCodes {
		return T("After registration, new printable backup codes will be shown once. Save them before closing. Your current backup codes stop working.")
	}
	return T("After registration, printable backup codes will be shown once. Save them before closing.")
}

func (qq *PasskeyRegisterDialogContent) PasswordDisabledNotice() *Text {
	return T("After setup, password sign-in is disabled for this account. Use passkeys and backup codes instead.")
}

func (qq *PasskeyRegisterDialogContent) NameLabel() *Text {
	return T("Passkey name (optional)")
}

func (qq *PasskeyRegisterDialogContent) DescriptionParagraph() *Paragraph {
	return &Paragraph{
		Text:      qq.Description(),
		StyleType: ParagraphStyleTypeSupporting,
	}
}

func (qq *PasskeyRegisterDialogContent) PasswordDisabledNoticeParagraph() *Paragraph {
	return &Paragraph{
		Text:      qq.PasswordDisabledNotice(),
		StyleType: ParagraphStyleTypeError,
	}
}

func (qq *PasskeyRegisterDialogContent) RecoveryCodesNoticeParagraph() *Paragraph {
	return &Paragraph{
		Text:      qq.RecoveryCodesNotice(),
		StyleType: ParagraphStyleTypeSupportingSmall,
	}
}

func (qq *PasskeyRegisterDialogContent) ErrorParagraph() *Paragraph {
	return &Paragraph{
		Widget: Widget[Paragraph]{
			ID: qq.ErrorID(),
		},
		Text:      Tu(""),
		StyleType: ParagraphStyleTypeErrorReserved,
	}
}

func (qq *PasskeyRegisterDialogContent) SubmitLabel() *Text {
	return T("Register passkey")
}

func (qq *PasskeyRegisterDialogContent) NameField() *TextField {
	return &TextField{
		Widget: Widget[TextField]{
			ID: qq.NameFieldID(),
		},
		Label:        qq.NameLabel(),
		Name:         qq.NameFieldName(),
		Type:         "text",
		Autocomplete: "off",
		HasAutofocus: true,
	}
}

func (qq *PasskeyRegisterDialogContent) SubmitButton() *Button {
	return &Button{
		Type:      "submit",
		Label:     qq.SubmitLabel(),
		StyleType: ButtonStyleTypeTonal,
	}
}
