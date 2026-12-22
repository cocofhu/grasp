// Package capacity serializes sandbox admission at the installation boundary.
package capacity

import (
	"context"
	"errors"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/plugins/identity/installation/api"
	installationschema "github.com/cocofhu/grasp/plugins/identity/installation/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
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

// Limit reads the persisted policy on the same connection as admission.
// Only an absent override falls back to the configured installation default.
func (l *Lock) Limit(ctx context.Context, fallback int) (int, error) {
	var setting installationschema.Setting
	err := l.db.For(ctx).Where(&installationschema.Setting{Key: api.KeyMaxSandboxes}).Take(&setting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fallback, nil
	}
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(setting.Value)
	if err != nil || n < 1 {
		return 0, errors.New("invalid installed sandbox capacity")
	}
	return n, nil
}
