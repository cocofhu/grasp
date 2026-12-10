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

// Handle lets a store join the caller's transaction or use its own connection.
type Handle struct{ db *gorm.DB }

func NewHandle(db *gorm.DB) Handle { return Handle{db: db} }

// Connection returns the stored handle with its original statement context.
func (h Handle) Connection() *gorm.DB { return h.db }

// For returns the original GORM handle with its existing statement context.
func (h Handle) For(ctx context.Context) *gorm.DB {
	if tx, _ := ctx.Value(transactionKey{}).(*gorm.DB); tx != nil {
		return tx
	}
	return h.db
}
