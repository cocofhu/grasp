package database

import (
	"context"

	"gorm.io/gorm"
)

type transactionKey struct{}

// WithTx carries the current transaction to stores participating in a unit of work.
func WithTx(ctx context.Context, tx *gorm.DB) context.Context {
	return context.WithValue(ctx, transactionKey{}, tx)
}

// InTransaction reports whether the caller already owns a storage transaction.
func InTransaction(ctx context.Context) bool {
	tx, _ := ctx.Value(transactionKey{}).(*gorm.DB)
	return tx != nil
}

// Handle lets a store join the caller's transaction or use its own connection.
type Handle struct{ db *gorm.DB }

func NewHandle(db *gorm.DB) Handle { return Handle{db: db} }

// For joins the caller transaction, falling back to the supplied GORM session.
// Use WithContext on the result to also bind the operation to a request lifetime.
func (h Handle) For(ctx context.Context) *gorm.DB {
	if tx, _ := ctx.Value(transactionKey{}).(*gorm.DB); tx != nil {
		return tx
	}
	return h.db
}
