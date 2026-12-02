package sqlx

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestTenantDBLastWriteAtRecordsReadWriteUseOnly(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tenant.sqlite")
	tenantDB := NewTenantDB(
		fmt.Sprintf("file:%s?%s", path, SQLiteQueryParamsReadOnly),
		fmt.Sprintf("file:%s?%s", path, SQLiteQueryParamsReadWrite),
	)
	t.Cleanup(func() {
		if err := tenantDB.Close(); err != nil {
			t.Error(err)
		}
	})

	if !tenantDB.LastWriteAt().IsZero() {
		t.Fatalf("last write of a new DB = %v, want zero", tenantDB.LastWriteAt())
	}

	beforeWrite := time.Now()
	if _, err := tenantDB.ReadWriteConn.ExecContext(ctx, "CREATE TABLE records (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	lastWriteAt := tenantDB.LastWriteAt()
	if lastWriteAt.Before(beforeWrite) {
		t.Fatalf("last write = %v, want at or after %v", lastWriteAt, beforeWrite)
	}

	rows, err := tenantDB.ReadOnlyConn.QueryContext(ctx, "SELECT id FROM records")
	if err != nil {
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if !tenantDB.LastWriteAt().Equal(lastWriteAt) {
		t.Fatalf("last write after a read = %v, want unchanged %v", tenantDB.LastWriteAt(), lastWriteAt)
	}

	beforeTx := time.Now()
	tx, err := tenantDB.Tx(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if tenantDB.LastWriteAt().Before(beforeTx) {
		t.Fatalf("last write after a read-write transaction = %v, want at or after %v", tenantDB.LastWriteAt(), beforeTx)
	}
}
