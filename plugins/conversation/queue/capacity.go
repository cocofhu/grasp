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

// New activations and renewals both acquire the execution row first, then
// this tenant lock until commit. Otherwise a count can observe an expired
// row while an uncommitted renewal of that same slot is still in flight.
func (p *PendingStore) lockCapacity(tx *gorm.DB) (int, error) {
	if p.capacity != nil && p.capacity.MaxConcurrentTurns == 0 {
		return 0, nil
	}
	var policy turnqueueschema.ChatCapacity
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&policy).Error; err != nil {
		if p.capacity == nil && errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	return policy.MaxConcurrentTurns, nil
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
