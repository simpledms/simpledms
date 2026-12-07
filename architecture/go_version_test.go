package architecture_test

import (
	"testing"

	"github.com/simpledms/simpledms/architecture"
)

// Images, CI and the linter use the Go version of go.mod; see CONTRIBUTING.md.
func TestGoVersionIsTheSameEverywhere(t *testing.T) {
	check := architecture.GoVersionCheck{
		Files: []string{"go.work", "Dockerfile", ".golangci.yml", ".github/workflows/*.yml"},
	}
	violations, err := check.Check(loadCodebase(t))
	if err != nil {
		t.Fatal(err)
	}
	requireNoViolations(t, violations)
}
