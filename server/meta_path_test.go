package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	migratemain "github.com/simpledms/simpledms/db/entmain/migrate"
	"github.com/simpledms/simpledms/db/enttenant/migrate"
	"github.com/simpledms/simpledms/db/sqlx"
	"github.com/simpledms/simpledms/model/main/tenant"
	"github.com/simpledms/simpledms/pathx"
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
			} else if info.Mode().Perm()&0o077 != 0 {
				t.Errorf("new data directory permissions = %04o, want owner access only", info.Mode().Perm())
			}
		})
	}
}

func TestDatabasesUseLiteralDataDirectory(t *testing.T) {
	meta := filepath.Join(t.TempDir(), "data %20#archive")
	if err := os.Mkdir(meta, 0o700); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(meta, "main.sqlite3")
	mainDB := sqlx.NewMainDB(mainPath)
	t.Cleanup(func() {
		if err := mainDB.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := mainDB.ReadWriteConn.ExecContext(t.Context(), "CREATE TABLE example (id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(mainPath); err != nil || info.Size() == 0 {
		t.Errorf("main database missing under the configured path: %v", err)
	}

	h := newActionTestHarness(t)
	_, organization := signUpAccount(t, h, "literal-path@example.com")
	migrations, err := migrate.NewMigrationsTenantFS()
	if err != nil {
		t.Fatal(err)
	}
	tenantDB, err := tenant.NewTenant(organization).Init(false, meta, migrations)
	if err != nil {
		t.Fatal(err)
	}
	if err := tenantDB.Close(); err != nil {
		t.Fatal(err)
	}
	dir, err := pathx.TenantDBPath(meta, organization.PublicID.String())
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dir, "tenant.sqlite3")); err != nil || info.Size() == 0 {
		t.Errorf("organization database missing under the configured path: %v", err)
	}
}

func TestMigrationsDoNotRewriteTheDatabaseDirectory(t *testing.T) {
	root := t.TempDir()
	meta := filepath.Join(root, "data_foreign_keys=1")
	other := filepath.Join(root, "data_foreign_keys=0")
	for _, dir := range []string{meta, other} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	migrations, err := migratemain.NewMigrationsMainFS()
	if err != nil {
		t.Fatal(err)
	}
	mainDB := dbMigrationsMainDB(false, meta, migrations)
	if err := mainDB.Close(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(meta, "main.sqlite3")); err != nil || info.Size() == 0 {
		t.Errorf("configured main database has no schema: %v", err)
	}
	if _, err := os.Stat(filepath.Join(other, "main.sqlite3")); !os.IsNotExist(err) {
		t.Errorf("migration wrote into another data directory: %v", err)
	}
	h := newActionTestHarness(t)
	_, organization := signUpAccount(t, h, "migration-path@example.com")
	tenantMigrations, err := migrate.NewMigrationsTenantFS()
	if err != nil {
		t.Fatal(err)
	}
	db, err := tenant.NewTenant(organization).Init(false, meta, tenantMigrations)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestResolveMetaPathRefusesExistingDatabaseAtLegacySQLitePath(t *testing.T) {
	dir := t.TempDir()
	for _, relative := range []string{"old#data", "old?data", "old%20data"} {
		t.Run(relative, func(t *testing.T) {
			workingDir := t.TempDir()
			oldPath := filepath.Join(workingDir, "old")
			if strings.Contains(relative, "%20") {
				oldPath = filepath.Join(workingDir, "old data", "main.sqlite3")
				if err := os.Mkdir(filepath.Dir(oldPath), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(oldPath, []byte("SQLite format 3\x00"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := resolveMetaPath(dir, filepath.Join(workingDir, relative))
			if err == nil || !strings.Contains(err.Error(), oldPath) {
				t.Fatalf("expected an error naming %s, got %v", oldPath, err)
			}
		})
	}
}

func TestNewDatabasesArePrivate(t *testing.T) {
	h := newActionTestHarness(t)
	_, tenant := signUpAccount(t, h, "private-databases@example.com")
	initTenantDB(t, h, tenant)
	dir, err := pathx.TenantDBPath(h.metaPath, tenant.PublicID.String())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(h.metaPath, "main.sqlite3"),
		dir,
		filepath.Join(dir, "tenant.sqlite3"),
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("%s permissions = %04o, want owner access only", path, perm)
		}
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
