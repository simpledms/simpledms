package sqlx

import (
	"context"
	"database/sql"
	"sync/atomic"
	"time"

	"entgo.io/ent/dialect"
)

// writeRecordingDriver records every use of the read-write driver of a tenant DB, so that
// background jobs can tell tenants with recent writes from idle ones. A transaction counts when
// it begins, even if it is rolled back later.
type writeRecordingDriver struct {
	*timingDriver
	lastWriteAt *atomic.Int64
}

func newWriteRecordingDriver(driver *timingDriver, lastWriteAt *atomic.Int64) *writeRecordingDriver {
	return &writeRecordingDriver{
		timingDriver: driver,
		lastWriteAt:  lastWriteAt,
	}
}

func (qq *writeRecordingDriver) record() {
	qq.lastWriteAt.Store(time.Now().UnixNano())
}

func (qq *writeRecordingDriver) Exec(ctx context.Context, query string, args, v any) error {
	qq.record()
	return qq.timingDriver.Exec(ctx, query, args, v)
}

func (qq *writeRecordingDriver) Query(ctx context.Context, query string, args, v any) error {
	qq.record()
	return qq.timingDriver.Query(ctx, query, args, v)
}

func (qq *writeRecordingDriver) Tx(ctx context.Context) (dialect.Tx, error) {
	qq.record()
	return qq.timingDriver.Tx(ctx)
}

func (qq *writeRecordingDriver) BeginTx(ctx context.Context, opts *sql.TxOptions) (dialect.Tx, error) {
	qq.record()
	return qq.timingDriver.BeginTx(ctx, opts)
}

func (qq *writeRecordingDriver) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	qq.record()
	return qq.timingDriver.ExecContext(ctx, query, args...)
}

func (qq *writeRecordingDriver) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	qq.record()
	return qq.timingDriver.QueryContext(ctx, query, args...)
}

var _ dialect.Driver = (*writeRecordingDriver)(nil)
