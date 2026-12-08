package workspace

import (
	"context"
	"time"

	"github.com/cocofhu/grasp/internal/database"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SandboxCapacityLock serializes sandbox admission across control-plane processes.
type SandboxCapacityLock struct {
	db database.Handle
}

func NewSandboxCapacityLock(db *gorm.DB) *SandboxCapacityLock {
	return &SandboxCapacityLock{db: database.NewHandle(db)}
}

// Acquire writes the shared lock row on the caller's transaction before the count.
func (l *SandboxCapacityLock) Acquire(ctx context.Context) error {
	return l.db.For(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}},
		DoUpdates: clause.Assignments(map[string]any{"updated_at": time.Now()}),
	}).Create(&models.Setting{Key: "internal.sandbox_capacity_lock", UpdatedAt: time.Now()}).Error
}
