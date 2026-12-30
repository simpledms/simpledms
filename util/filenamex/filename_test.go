package filenamex_test

import (
	"testing"

	"github.com/simpledms/simpledms/util/filenamex"
)

// Browsers and search cannot handle such a name.
func TestNameWithBrokenCharactersIsNotAllowed(t *testing.T) {
	const name = "Rechnung M\x84rz.txt"
	if filenamex.IsAllowed(name) {
		t.Errorf("%q is allowed", name)
	}
	if !filenamex.IsAllowed("Rechnung März.txt") {
		t.Error("umlauts are not allowed")
	}
}
