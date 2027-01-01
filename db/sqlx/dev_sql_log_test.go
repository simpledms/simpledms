package sqlx

import (
	"log"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simpledms/simpledms/db/entmain/session"
)

func TestDevelopmentSQLLogOmitsBoundValues(t *testing.T) {
	t.Setenv(devSQLLogDisabledEnv, "false")
	db := NewMainDB(filepath.Join(t.TempDir(), "main.sqlite3"))
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	_, err := db.ReadWriteConn.ExecContext(t.Context(), "CREATE TABLE sessions (id INTEGER, value TEXT)")
	if err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	db.Debug()

	const value = "private-session-value"
	_, err = db.ReadOnlyConn.Session.Query().Where(session.Value(value)).Exist(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), value) {
		t.Error("development log exposed a query parameter")
	}
	for _, want := range []string{"SELECT", "sessions", "elapsed="} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("development log is missing %q", want)
		}
	}
}
