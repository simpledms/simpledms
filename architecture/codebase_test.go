package architecture_test

import (
	"sync"
	"testing"

	"github.com/simpledms/simpledms/architecture"
)

// The module is parsed once for all fitness functions of this package.
var parseModule = sync.OnceValues(func() (*architecture.Codebase, error) {
	return architecture.NewCodebase("..")
})

func loadCodebase(t *testing.T) *architecture.Codebase {
	t.Helper()
	codebase, err := parseModule()
	if err != nil {
		t.Fatal(err)
	}
	return codebase
}

func requireNoViolations(t *testing.T, violations []architecture.Violation) {
	t.Helper()
	for _, violation := range violations {
		t.Error(violation.String())
	}
}
