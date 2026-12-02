package sqlx

import (
	"log"
	"sync/atomic"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"

	"github.com/simpledms/simpledms/db/enttenant"
)

type TenantDB struct {
	*DB[*enttenant.Client, *enttenant.Tx]
	// Unix nanoseconds; zero if the read-write connection was not used since the DB was opened.
	lastWriteAt atomic.Int64
}

func NewTenantDB(readOnlyDataSourceURL, readWriteDataSourceURL string) *TenantDB {
	tenantDB := &TenantDB{}

	// read only
	readOnlyDrv, err := sql.Open(dialect.SQLite, readOnlyDataSourceURL)
	if err != nil {
		log.Fatalf("failed opening connection to sqlite: %v", err)
	}
	configureReadOnlyPool(readOnlyDrv.DB())
	readOnlyConn := enttenant.NewClient(enttenant.Driver(newTimingDriver(readOnlyDrv)))

	// read write
	readWriteDrv, err := sql.Open(dialect.SQLite, readWriteDataSourceURL)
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
