// Package namex cleans names that users type for things they create, such as folders and tags.
package namex

import (
	"net/http"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/simpledms/simpledms/util/e"
)

// Clean makes names equal that cannot be told apart in a list. It removes surrounding whitespace
// and invisible characters, and stores letters such as ü as one character, not as u and dots.
func Clean(name string) string {
	return norm.NFC.String(strings.TrimFunc(name, func(r rune) bool {
		// The flags of England, Scotland and Wales end with invisible tag characters.
		isTagCharacter := r >= 0xE0020 && r <= 0xE007F
		return unicode.IsSpace(r) || (unicode.Is(unicode.Cf, r) && !isTagCharacter)
	}))
}

// Normalize cleans the name and refuses it if nothing visible is left.
func Normalize(name string) (string, error) {
	name = Clean(name)
	if name == "" {
		return "", e.NewHTTPErrorf(http.StatusBadRequest, "Please enter a name.")
	}
	return name, nil
}
