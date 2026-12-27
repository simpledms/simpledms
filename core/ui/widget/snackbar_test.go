package widget

import (
	"strings"
	"testing"
)

func TestSnackbarDisableAutoDismiss(t *testing.T) {
	snackbar := NewSnackbarf("Persistent warning").DisableAutoDismiss()
	if got := snackbar.GetAutoDismissTimeout(); got != 0 {
		t.Fatalf("expected auto-dismiss timeout 0, got %d", got)
	}
}

// An error must not look like a confirmation, and must stay long enough to be read.
func TestErrorSnackbarDiffersFromConfirmation(t *testing.T) {
	confirmation := NewSnackbarf("Saved.")
	failure := NewSnackbarf("Could not save.").SetIsError(true)

	if confirmation.GetAutoDismissTimeout() >= failure.GetAutoDismissTimeout() {
		t.Fatalf(
			"expected the error to stay longer, got %d ms and %d ms",
			confirmation.GetAutoDismissTimeout(),
			failure.GetAutoDismissTimeout(),
		)
	}
	confirmationHTML := renderWidgetHTML(t, "Snackbar", confirmation, "snackbar.gohtml")
	if !strings.Contains(confirmationHTML, `role="status"`) ||
		strings.Contains(confirmationHTML, "bg-error-container") {
		t.Fatalf("expected a neutral status, got: %s", confirmationHTML)
	}
	failureHTML := renderWidgetHTML(t, "Snackbar", failure, "snackbar.gohtml")
	if !strings.Contains(failureHTML, `role="alert"`) ||
		!strings.Contains(failureHTML, "bg-error-container") {
		t.Fatalf("expected an alert in error colors, got: %s", failureHTML)
	}
}
