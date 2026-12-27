package server

import (
	"strings"
	"testing"
)

func assertContains(t *testing.T, body string, want string) {
	t.Helper()
	if !strings.Contains(body, want) {
		t.Errorf("response does not contain %q: %s", want, body)
	}
}
