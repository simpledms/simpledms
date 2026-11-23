package server

import (
	"os"
	"strings"
	"testing"

	migratemain "github.com/simpledms/simpledms/db/entmain/migrate"
)

// S3 is the only storage backend, so the server must not start without one.
func TestPrepareFailsWithoutS3Endpoint(t *testing.T) {
	clearMainIdentity(t)
	unsetSimpleDMSEnv(t)

	migrationsMainFS, err := migratemain.NewMigrationsMainFS()
	if err != nil {
		t.Fatal(err)
	}
	serverx := &Server{
		metaPath:         t.TempDir(),
		assetsFS:         os.DirFS(t.TempDir()),
		migrationsMainFS: migrationsMainFS,
	}

	preparedServer, err := serverx.Prepare()
	if err == nil {
		t.Fatal("expected Prepare to fail without an S3 endpoint")
	}
	if preparedServer != nil {
		t.Fatal("expected no prepared server")
	}
	if !strings.Contains(err.Error(), "no storage endpoint configured") {
		t.Fatalf("expected missing storage endpoint error, got %v", err)
	}
}

// unsetSimpleDMSEnv removes inherited SimpleDMS configuration, for example from a developer
// .env file, for the duration of the test.
func unsetSimpleDMSEnv(t *testing.T) {
	t.Helper()

	for _, keyValue := range os.Environ() {
		key, _, _ := strings.Cut(keyValue, "=")
		if !strings.HasPrefix(key, "SIMPLEDMS_") {
			continue
		}
		// t.Setenv restores the original value after the test
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}
