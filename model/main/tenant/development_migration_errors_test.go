package tenant

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/simpledms/simpledms/db/entmain"
	"github.com/simpledms/simpledms/db/sqlx"
)

// A failing development schema migration is returned to the caller, which decides whether the
// process continues; it must not exit the process.
func TestExecuteDBMigrationsInDevelopmentModeReturnsColumnError(t *testing.T) {
	// virtual tables cannot be altered, so the public_id column cannot be added
	tenantDB := newTestTenantDBWithSchema(t, "CREATE VIRTUAL TABLE tags USING fts5(name)")

	err := NewTenant(&entmain.Tenant{}).ExecuteDBMigrations(true, t.TempDir(), nil, tenantDB)

	if err == nil {
		t.Fatal("failing public_id column migration was not returned")
	}
}

func TestExecuteDBMigrationsInDevelopmentModeReturnsSchemaError(t *testing.T) {
	// a view occupies the name of a table the schema creates
	tenantDB := newTestTenantDBWithSchema(t, "CREATE VIEW spaces AS SELECT 1 AS id")

	err := NewTenant(&entmain.Tenant{}).ExecuteDBMigrations(true, t.TempDir(), nil, tenantDB)

	if err == nil {
		t.Fatal("failing development schema creation was not returned")
	}
}

func newTestTenantDBWithSchema(t *testing.T, statement string) *sqlx.TenantDB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tenant.sqlite3")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(statement); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	tenantDB := sqlx.NewTenantDB(
		fmt.Sprintf("file:%s?%s", path, sqlx.SQLiteQueryParamsReadOnly),
		fmt.Sprintf("file:%s?%s", path, sqlx.SQLiteQueryParamsReadWrite),
	)
	t.Cleanup(func() { _ = tenantDB.Close() })
	return tenantDB
}
