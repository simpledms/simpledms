package server

import (
	"context"
	"database/sql"
	"errors"

	"entgo.io/ent/dialect"
)

// mcpQueryErrorDriver fails every query inside a transaction whose SQL contains statement.
type mcpQueryErrorDriver struct {
	dialect.Driver
	statement string
}

func (d *mcpQueryErrorDriver) Tx(ctx context.Context) (dialect.Tx, error) {
	tx, err := d.Driver.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &mcpQueryErrorTx{Tx: tx, driver: d}, nil
}

func (d *mcpQueryErrorDriver) BeginTx(
	ctx context.Context,
	opts *sql.TxOptions,
) (dialect.Tx, error) {
	beginner, ok := d.Driver.(interface {
		BeginTx(context.Context, *sql.TxOptions) (dialect.Tx, error)
	})
	if !ok {
		return nil, errors.New("underlying driver does not support BeginTx")
	}
	// The caller owns the returned transaction wrapper; a deferred rollback here would close it.
	tx, err := beginner.BeginTx(ctx, opts) // NOSONAR
	if err != nil {
		return nil, err
	}
	return &mcpQueryErrorTx{Tx: tx, driver: d}, nil
}
