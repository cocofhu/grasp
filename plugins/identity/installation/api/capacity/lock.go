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
	return l.positiveSetting(ctx, api.KeyMaxSandboxes, fallback)
}

// IdleTTL reads the shared idle policy before automatic reclamation.
// An unreadable setting must defer reclamation rather than shorten the TTL.
func (l *Lock) IdleTTL(ctx context.Context, fallback time.Duration) (time.Duration, error) {
	minutes, err := l.positiveSetting(ctx, api.KeySandboxIdleTTLMin, 0)
	if err != nil {
		return 0, err
	}
	if minutes == 0 {
		return fallback, nil
	}
	if int64(minutes) > int64((1<<63-1)/time.Minute) {
		return 0, errors.New("invalid sandbox idle duration")
	}
	return time.Duration(minutes) * time.Minute, nil
}

func (l *Lock) positiveSetting(ctx context.Context, key string, fallback int) (int, error) {
	var setting installationschema.Setting
	err := l.db.For(ctx).WithContext(ctx).Where(&installationschema.Setting{Key: key}).Take(&setting).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fallback, nil
	}
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(setting.Value)
	if err != nil || n < 1 {
		return 0, errors.New("invalid installed sandbox limit")
	}
	return n, nil
}
