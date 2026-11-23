package e

import (
	"net/http"
	"testing"
)

func TestHTTPErrorfShowsMessageInSnackbarAndJSON(t *testing.T) {
	err := NewHTTPErrorf(http.StatusBadRequest, "Field «%s» is invalid. Try again.", "Date")

	assertHTTPError(
		t,
		err,
		"field «date» is invalid, try again",
		"Field «Date» is invalid. Try again.",
	)
}

func assertHTTPError(
	t *testing.T,
	err *HTTPError,
	wantError string,
	wantMessage string,
) {
	t.Helper()
	if got := err.Error(); got != wantError {
		t.Errorf("Error() = %q, want %q", got, wantError)
	}
	if got := err.Message(); got != wantMessage {
		t.Errorf("Message() = %q, want %q", got, wantMessage)
	}
}
