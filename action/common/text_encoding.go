package common

import "unicode/utf8"

// isUTF8 reports whether the text is UTF-8. isCut tells that it can end within a character.
func isUTF8(text []byte, isCut bool) bool {
	for len(text) > 0 {
		r, size := utf8.DecodeRune(text)
		if r == utf8.RuneError && size == 1 {
			return isCut && !utf8.FullRune(text)
		}
		text = text[size:]
	}
	return true
}
