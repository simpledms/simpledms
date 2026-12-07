package architecture_test

import (
	"testing"

	"github.com/simpledms/simpledms/architecture"
)

// See docs/invariants/privacy_bypass_scope.md: an Allow decision disables the policies of
// both databases for every context derived from it.
func TestPrivacyBypassContextsNeverBecomeRequestContexts(t *testing.T) {
	check := architecture.PrivacyBypassCheck{
		Packages:           []string{"..."},
		BackgroundPackages: []string{"cmd/...", "scheduler"},
	}
	requireNoViolations(t, check.Check(loadCodebase(t)))
}
