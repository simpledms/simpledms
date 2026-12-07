package architecture_test

import (
	"testing"

	"github.com/simpledms/simpledms/architecture"
)

// See "Naming" in AGENTS.md: one file per struct, named after it, with the struct's methods.
func TestEachStructHasAFileOfItsOwn(t *testing.T) {
	check := architecture.StructFileCheck{
		Packages: []string{"..."},
	}
	requireNoViolations(t, check.Check(loadCodebase(t)))
}
