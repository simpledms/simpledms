package server

import (
	"context"
	"errors"
	"strings"

	"entgo.io/ent/dialect"
)

var errMCPInjectedQuery = errors.New("injected database failure")

type mcpQueryErrorTx struct {
	dialect.Tx
	driver *mcpQueryErrorDriver
}

func (tx *mcpQueryErrorTx) Query(ctx context.Context, query string, args, v any) error {
	if strings.Contains(query, tx.driver.statement) {
		return errMCPInjectedQuery
	}
	return tx.Tx.Query(ctx, query, args, v)
}
