// Package capacity serializes sandbox admission at the installation boundary.
package capacity

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/storage/database"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
)

// Lock serializes sandbox admission across control-plane processes.
type Lock struct {
	db database.Handle
}

func NewLock(db *gorm.DB) *Lock {
	return &Lock{db: database.NewHandle(db)}
}

// Acquire writes the shared lock row on the caller's transaction before the count.
func (l *Lock) Acquire(ctx context.Context) error {
	return l.db.For(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}},
		DoUpdates: clause.Assignments(map[string]any{"updated_at": time.Now()}),
	}).Create(&installationschema.Setting{Key: "internal.sandbox_capacity_lock", UpdatedAt: time.Now()}).Error
}
