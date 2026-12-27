package language

import (
	"testing"
)

func TestAccountsCanUseEveryInterfaceLanguage(t *testing.T) {
	for _, tag := range []string{"en", "de", "fr", "it"} {
		if got := FromBCP47(tag).Tag().String(); got != tag {
			t.Errorf("FromBCP47(%q) has tag %q", tag, got)
		}
	}
	if got := FromBCP47("es"); got != English {
		t.Errorf("FromBCP47 of a language without translation = %s, want %s", got, English)
	}
}
