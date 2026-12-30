package sqlx

import (
	stdsql "database/sql"
	"log"
	"sync/atomic"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/mattn/go-sqlite3"

	"github.com/simpledms/simpledms/db/enttenant"
)

const tenantDriver = "sqlite3_tenant"

func init() {
	// ICU collations belong to individual SQLite connections, including those opened later by the pool.
	stdsql.Register(tenantDriver, &sqlite3.SQLiteDriver{ConnectHook: func(conn *sqlite3.SQLiteConn) error {
		_, err := conn.Exec("SELECT icu_load_collation('root', 'file_name', 'SECONDARY')", nil)
		return err
	}})
}

type TenantDB struct {
	*DB[*enttenant.Client, *enttenant.Tx]
	// Unix nanoseconds; zero if the read-write connection was not used since the DB was opened.
	lastWriteAt atomic.Int64
}

func NewTenantDB(readOnlyDataSourceURL, readWriteDataSourceURL string) *TenantDB {
	tenantDB := &TenantDB{}

	// read only
	readOnlyDrv, err := sql.Open(tenantDriver, readOnlyDataSourceURL)
	if err != nil {
		log.Fatalf("failed opening connection to sqlite: %v", err)
	}
	configureReadOnlyPool(readOnlyDrv.DB())
	readOnlyConn := enttenant.NewClient(enttenant.Driver(newTimingDriver(readOnlyDrv)))

	// read write
	readWriteDrv, err := sql.Open(tenantDriver, readWriteDataSourceURL)
	if err != nil {
		log.Fatalf("failed opening connection to sqlite: %v", err)
	}
	configureReadWritePool(readWriteDrv.DB())
	readWriteConn := enttenant.NewClient(enttenant.Driver(
		newWriteRecordingDriver(newTimingDriver(readWriteDrv), &tenantDB.lastWriteAt),
	))

	tenantDB.DB = newDB(readOnlyConn, readWriteConn, readWriteDataSourceURL)
	return tenantDB
}

// LastWriteAt returns when the read-write connection was last used, by a request or a
// background job, or the zero time if it was not used since the DB was opened.
func (qq *TenantDB) LastWriteAt() time.Time {
	nanos := qq.lastWriteAt.Load()
	if nanos == 0 {
		return time.Time{}
	}
	return time.Unix(0, nanos)
}
