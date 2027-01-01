package systemstatus

import (
	"context"
	"log"
	"strings"
	"testing"
)

func TestProbeKeepsPanicValuesOutOfStatusAndLogs(t *testing.T) {
	var output strings.Builder
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)

	const value = "private service credentials"
	detail, err := startProbe(t.Context(), func(context.Context) (string, error) {
		panic(value)
	}).wait()
	if err == nil || strings.Contains(err.Error(), value) || strings.Contains(detail, value) ||
		strings.Contains(output.String(), value) {
		t.Error("a failed probe must report the failure without disclosing the panic value")
	}
}
