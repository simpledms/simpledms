package recoverx

import (
	"log"
	"strings"
	"testing"
)

func TestRecoverKeepsPanicValuesOutOfLogs(t *testing.T) {
	var output strings.Builder
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)

	func() {
		defer Recover("open file")
		panic("private file contents")
	}()
	if strings.Contains(output.String(), "private file contents") ||
		!strings.Contains(output.String(), "open file") || !strings.Contains(output.String(), "panic_type=string") {
		t.Error("log should identify the operation and panic type without the panic value")
	}
}
