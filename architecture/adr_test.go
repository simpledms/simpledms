package architecture_test

import (
	"testing"

	"github.com/simpledms/simpledms/architecture"
)

func TestDecisionRecordsStateDateAndStatus(t *testing.T) {
	check := architecture.ADRCheck{
		Dir: "docs/adrs",
	}
	violations, err := check.Check(loadCodebase(t))
	if err != nil {
		t.Fatal(err)
	}
	requireNoViolations(t, violations)
}
