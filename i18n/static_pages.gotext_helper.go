package i18n

import (
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// gotext helper for static page labels;
// necessary because they are not auto detected by `gotext update`
//
//nolint:unused // gotext discovers these translation labels without a runtime call.
func staticPagesGotextHelper() {
	pp := message.NewPrinter(language.English)
	pp.Sprintf("About")
	pp.Sprintf("Legal")
	pp.Sprintf("Imprint")
	pp.Sprintf("Privacy policy")
	pp.Sprintf("Terms of service")
}

// gotext helper for the form label of the field ClientID;
// necessary because the extraction skips fields that end with ID
//
//nolint:unused // gotext discovers these translation labels without a runtime call.
func clientIDFieldGotextHelper() {
	pp := message.NewPrinter(language.English)
	pp.Sprintf("Client id")
}
