package server

import (
	"context"
	"errors"
	"strings"

	"entgo.io/ent/dialect"
)

type webDAVCommitHookTx struct {
	dialect.Tx
	driver  *webDAVCommitHookDriver
	matched bool
}

func (tx *webDAVCommitHookTx) Exec(ctx context.Context, query string, args, v any) error {
	tx.match(query)
	return tx.Tx.Exec(ctx, query, args, v)
}

func (tx *webDAVCommitHookTx) Query(ctx context.Context, query string, args, v any) error {
	tx.match(query)
	return tx.Tx.Query(ctx, query, args, v)
}

func (tx *webDAVCommitHookTx) Commit() error {
	if tx.driver.beforeCommit != nil && tx.matched && tx.driver.armed.CompareAndSwap(true, false) {
		if err := tx.driver.beforeCommit(); err != nil {
			return errors.Join(err, tx.Rollback())
		}
	}
	if err := tx.Tx.Commit(); err != nil {
		return err
	}
	if tx.driver.afterCommit != nil && tx.matched && tx.driver.armed.CompareAndSwap(true, false) {
		return tx.driver.afterCommit()
	}
	return nil
}

func (tx *webDAVCommitHookTx) match(query string) {
	if strings.Contains(query, tx.driver.statement) {
		tx.matched = true
	}
}
