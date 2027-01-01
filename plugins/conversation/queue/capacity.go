package turnqueue

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

var errTurnCapacity = errors.New("all execution slots are occupied")

// OpenPendingStore provisions the per-tenant lock without storing the
// configured limit or changing an existing row.
func OpenPendingStore(db *gorm.DB, maxConcurrentTurns func() int) (*PendingStore, error) {
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&turnqueueschema.ChatCapacity{}).Error; err != nil {
		return nil, err
	}
	p := NewPendingStore(db)
	// Activations and renewals lock the execution first and the tenant second.
	// Keep this order even while the limit is zero. An in-flight renewal must
	// finish before a newly enabled limit counts the live leases.
	p.lockCapacity = func(tx *gorm.DB) (int, error) {
		if err := tx.Select("tenant_id").Clauses(clause.Locking{Strength: "UPDATE"}).Take(&turnqueueschema.ChatCapacity{}).Error; err != nil {
			return 0, err
		}
		return maxConcurrentTurns(), nil
	}
	return p, nil
}

func (p *PendingStore) reserveExecution(tx *gorm.DB, key string) error {
	limit, err := p.lockCapacity(tx)
	if err != nil || limit == 0 {
		return err
	}
	var used int64
	if err := tx.Model(&turnqueueschema.ChatExecution{}).
		Where("claim IS NOT NULL AND session_id <> ? AND expires_at > "+clockMillis(tx), key).
		Count(&used).Error; err != nil {
		return err
	}
	if used >= int64(limit) {
		return errTurnCapacity
	}
	return nil
}
