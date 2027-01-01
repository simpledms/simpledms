package scheduler

import (
	"log"
	"strings"
	"testing"
)

func TestRunRecoveringRestartsJobAfterPanicAndStopsWhenJobReturns(t *testing.T) {
	var output strings.Builder
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)

	calls := 0
	job := func() {
		calls++
		if calls < 3 {
			panic("job failed")
		}
	}

	(&Scheduler{}).runRecovering("test job", 0, job)

	if calls != 3 {
		t.Fatalf("job calls = %d, want 3", calls)
	}
	if strings.Contains(output.String(), "job failed") || !strings.Contains(output.String(), "test job") {
		t.Error("scheduler should log the job name without the panic value")
	}
}
