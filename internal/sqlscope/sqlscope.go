// Package sqlscope binds a transaction to its own database handle.
package sqlscope

import (
	"context"
	"database/sql"
)

type key struct{}
type binding struct {
	db *sql.DB
	tx *sql.Tx
}

func With(ctx context.Context, db *sql.DB, tx *sql.Tx) context.Context {
	return context.WithValue(ctx, key{}, binding{db, tx})
}

func Tx(ctx context.Context, db *sql.DB) *sql.Tx {
	b, _ := ctx.Value(key{}).(binding)
	if b.db == db {
		return b.tx
	}
	return nil
}

type SessionSQL interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func Handle(ctx context.Context, db *sql.DB) SessionSQL {
	if tx := Tx(ctx, db); tx != nil {
		return tx
	}
	return db
}
