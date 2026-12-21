package turnqueue

import (
	"encoding/json"
	"slices"

	"github.com/cocofhu/grasp/internal/filestore"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

// Claims uses the payload store shared by the controllers of this FIFO.
func (p *PendingStore) Claims() filestore.ClaimStore {
	if !p.enabled() {
		return nil
	}
	store, err := filestore.FromDB(p.db)
	if err != nil {
		return nil
	}
	return store.Claims()
}

// Abandoned reports a positively identified owner exit. A missing or
// incompatible claim is not permission to interrupt an active worker.
func (p *PendingStore) Abandoned(payload []byte) bool {
	claims := p.Claims()
	if claims == nil {
		return false
	}
	var head struct{ Claim string }
	if json.Unmarshal(payload, &head) != nil || head.Claim == "" {
		return false
	}
	abandoned, err := claims.ClaimAbandoned(head.Claim)
	return err == nil && abandoned
}

// AbandonedSessions avoids reading any payload bytes for local workers.
// Bounded batches query only active heads belonging to other controllers.
func (p *PendingStore) AbandonedSessions(local func(string) bool) ([]string, error) {
	if p.Claims() == nil {
		return nil, nil
	}
	var ids []string
	query := p.db.Model(&turnqueueschema.ChatPendingTurn{}).Where("position = ? AND started = ?", 0, true)
	if err := query.Pluck("session_id", &ids).Error; err != nil {
		return nil, err
	}
	var keys []string
	for batch := range slices.Chunk(slices.DeleteFunc(ids, local), 256) {
		var heads []turnqueueschema.ChatPendingTurn
		if err := p.db.Select("session_id", "payload").Where("session_id IN ? AND position = ? AND started = ?", batch, 0, true).Find(&heads).Error; err != nil {
			return keys, err
		}
		for _, head := range heads {
			if p.Abandoned(head.Payload) {
				keys = append(keys, head.SessionID)
			}
		}
	}
	return keys, nil
}

// RetireClaim removes crash evidence after a successful replacement. A
// live owner's lock prevents cleanup even during a startup takeover.
func (p *PendingStore) RetireClaim(payload []byte) {
	claims := p.Claims()
	var head struct{ Claim string }
	if claims == nil || json.Unmarshal(payload, &head) != nil || head.Claim == "" {
		return
	}
	if abandoned, err := claims.ClaimAbandoned(head.Claim); err == nil && abandoned {
		if release, err := claims.HoldClaim(head.Claim); err == nil {
			release()
		}
	}
}
