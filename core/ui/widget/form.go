package widget

type Form struct {
	Widget[Form]
	HTMXAttrs

	SubmitLabel         *Text
	IsMultipartFormData bool
	HiddenSubmit        bool

	Children []IWidget

	submitButton *Button
}

// GetSubmitAttrs names the trigger, because elements with a request and no trigger are links.
func (qq *Form) GetSubmitAttrs() HTMXAttrs {
	attrs := qq.HTMXAttrs
	if attrs.HxTrigger == "" {
		attrs.HxTrigger = "submit"
	}
	return attrs
}

func (qq *Form) GetSubmitButton() *Button {
	if qq.SubmitLabel == nil {
		return nil
	}

	if qq.submitButton == nil {
		qq.submitButton = &Button{
			Type:      "submit",
			Label:     qq.SubmitLabel,
			FormID:    qq.GetID(),
			StyleType: ButtonStyleTypeTonal,
		}
	}

	return qq.submitButton
}
