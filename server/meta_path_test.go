package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// -meta: an absolute path is used as it is. A relative path is resolved in the working directory
// and cannot leave it.
func TestNewServerResolvesMetaPath(t *testing.T) {
	workingDir := t.TempDir()
	t.Chdir(workingDir)
	absolute := filepath.Join(t.TempDir(), "meta")
	for _, tc := range []struct {
		name     string
		metaPath string
		want     string
	}{
		{name: "absolute", metaPath: absolute, want: absolute},
		{name: "relative", metaPath: "data/meta", want: filepath.Join(workingDir, "data", "meta")},
		{name: "relative outside the working directory", metaPath: "../meta", want: filepath.Join(workingDir, "meta")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := NewServer(tc.metaPath, true, 0, fstest.MapFS{}, false, false).metaPath
			if got != tc.want {
				t.Fatalf("meta path %q, want %q", got, tc.want)
			}
			if info, err := os.Stat(got); err != nil || !info.IsDir() {
				t.Fatalf("meta path %q was not created: %v", got, err)
			}
		})
	}
}

// Earlier versions joined an absolute -meta path to the working directory. While the data is
// still at that old location, the server must not start with an empty data directory instead.
func TestResolveMetaPathRefusesAbsolutePathWhileDataIsAtOldLocation(t *testing.T) {
	workingDir := t.TempDir()
	metaPath := filepath.Join(t.TempDir(), "meta")
	oldMetaPath := filepath.Join(workingDir, metaPath)
	writeMainDB(t, oldMetaPath)

	if _, err := resolveMetaPath(workingDir, metaPath); err == nil || !strings.Contains(err.Error(), oldMetaPath) {
		t.Fatalf("expected an error naming %s, got %v", oldMetaPath, err)
	}

	// once the data was moved, the old location doesn't matter anymore
	writeMainDB(t, metaPath)
	got, err := resolveMetaPath(workingDir, metaPath)
	if err != nil || got != metaPath {
		t.Fatalf("got %q, %v; want %q", got, err, metaPath)
	}
}

func writeMainDB(t *testing.T, metaPath string) {
	t.Helper()
	if err := os.MkdirAll(metaPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(metaPath, "main.sqlite3"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}
