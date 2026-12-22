package turnqueue

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

var errTurnCapacity = errors.New("all execution slots are occupied")

// OpenPendingStore checks the elected policy before this process can admit
// work. Changing the policy requires a drained installation.
func OpenPendingStore(db *gorm.DB, limit int) (*PendingStore, error) {
	if limit < 0 {
		return nil, errors.New("negative turn limit")
	}
	row := turnqueueschema.ChatCapacity{MaxConcurrentTurns: limit}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return nil, err
	}
	var current turnqueueschema.ChatCapacity
	if err := db.Take(&current).Error; err != nil {
		return nil, err
	}
	if current.MaxConcurrentTurns != limit {
		return nil, errors.New("engine.max_concurrent_turns differs from the installed tenant policy")
	}
	p := NewPendingStore(db)
	p.capacity = &current
	return p, nil
}

// Lock only new activations. Queue insertion, renewals, completion and
// cancellation do not need this lock. A fresh READ COMMITTED snapshot after
// the lock sees the preceding allocation. The execution row is its reservation.
func (p *PendingStore) reserveExecution(tx *gorm.DB, key string) error {
	if p.capacity != nil && p.capacity.MaxConcurrentTurns == 0 {
		return nil
	}
	var policy turnqueueschema.ChatCapacity
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&policy).Error; err != nil {
		// A standalone writer may be used before the first server boot.
		if p.capacity == nil && errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if policy.MaxConcurrentTurns == 0 && p.capacity == nil {
		return nil
	}
	var used int64
	if err := tx.Model(&turnqueueschema.ChatExecution{}).
		Where("claim IS NOT NULL AND session_id <> ? AND expires_at > "+clockMillis(tx), key).
		Count(&used).Error; err != nil {
		return err
	}
	if used >= int64(policy.MaxConcurrentTurns) {
		return errTurnCapacity
	}
	return nil
}
