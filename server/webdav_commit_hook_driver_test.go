package server

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"

	"entgo.io/ent/dialect"
)

// webDAVCommitHookDriver fires one hook after arming. beforeTx runs when the next transaction is
// started, before it acquires a connection. beforeCommit runs inside the first commit of a
// transaction that executed a statement containing statement; its error rolls the transaction
// back and is returned from Commit. afterCommit runs after such a commit succeeded; its error is
// returned from Commit, which makes the commit ambiguous to the caller. beforeQuery runs before the first query outside a
// transaction that contains statement; its error is returned instead of running the query.
type webDAVCommitHookDriver struct {
	dialect.Driver
	statement    string
	beforeTx     func()
	beforeCommit func() error
	afterCommit  func() error
	beforeQuery  func() error
	armed        atomic.Bool
}

func (d *webDAVCommitHookDriver) Tx(ctx context.Context) (dialect.Tx, error) {
	d.runBeforeTx()
	tx, err := d.Driver.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &webDAVCommitHookTx{Tx: tx, driver: d}, nil
}

func (d *webDAVCommitHookDriver) BeginTx(
	ctx context.Context,
	opts *sql.TxOptions,
) (dialect.Tx, error) {
	beginner, ok := d.Driver.(interface {
		BeginTx(context.Context, *sql.TxOptions) (dialect.Tx, error)
	})
	if !ok {
		return nil, errors.New("underlying driver does not support BeginTx")
	}
	d.runBeforeTx()
	// The caller owns the returned transaction wrapper; a deferred rollback here would close it.
	tx, err := beginner.BeginTx(ctx, opts) // NOSONAR
	if err != nil {
		return nil, err
	}
	return &webDAVCommitHookTx{Tx: tx, driver: d}, nil
}

func (d *webDAVCommitHookDriver) runBeforeTx() {
	if d.beforeTx != nil && d.armed.CompareAndSwap(true, false) {
		d.beforeTx()
	}
}

func (d *webDAVCommitHookDriver) Query(ctx context.Context, query string, args, v any) error {
	if d.beforeQuery != nil && strings.Contains(query, d.statement) &&
		d.armed.CompareAndSwap(true, false) {
		if err := d.beforeQuery(); err != nil {
			return err
		}
	}
	return d.Driver.Query(ctx, query, args, v)
}
