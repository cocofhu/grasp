package turnqueue

import (
	"encoding/json"
	"errors"
	"io/fs"
	"slices"

	"github.com/cocofhu/grasp/internal/filestore"
	turnqueueschema "github.com/cocofhu/grasp/internal/turnqueue/schema"
)

// persistClaimed runs under persistMu. ClaimSaved can publish an already
// dispatched head before the pump runs. Keep its lock through activation,
// checkpoint edits and retries until a durable write removes that head.
func (s *Session[T]) persistClaimed(st persistState[T]) error {
	head, started := st.active, st.hasActive
	if !started && len(st.pending) > 0 && isResuming(st.pending[0]) {
		head, started = st.pending[0], true
	}
	held := s.releaseClaim != nil
	if started && !held && s.cfg.HoldActive != nil {
		release, err := s.cfg.HoldActive(head)
		if err != nil {
			return err
		}
		s.releaseClaim = release
	}
	var err error
	if guardTurn(func() { err = s.cfg.Persist(st.active, st.hasActive, st.pending) }) != nil {
		err = ErrPendingSave
	}
	// A failed edit preserves the previous owner, except when the
	// conditional write established that another controller took over.
	keep := started
	if err != nil {
		keep = held && !errors.Is(err, ErrQueueReplaced)
	}
	if !keep && s.releaseClaim != nil {
		s.releaseClaim(true)
		s.releaseClaim = nil
	}
	return err
}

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

// claimState distinguishes a live lock from a missing marker. A storage
// error cannot establish that the owner has exited.
func (p *PendingStore) claimState(payload []byte) (abandoned bool, err error) {
	claims := p.Claims()
	var head struct{ Claim string }
	if claims == nil || json.Unmarshal(payload, &head) != nil || head.Claim == "" {
		return false, fs.ErrNotExist
	}
	return claims.ClaimAbandoned(head.Claim)
}

// Abandoned requires positive exit evidence for periodic discovery.
func (p *PendingStore) Abandoned(payload []byte) bool {
	abandoned, err := p.claimState(payload)
	return err == nil && abandoned
}

// Startup can also recover queues written without process-lifetime locks.
// A concurrent worker locks its marker before publishing a started head.
func (p *PendingStore) CanRestoreAtStartup(payload []byte) (bool, error) {
	abandoned, err := p.claimState(payload)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	return abandoned, err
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
	var firstErr error
	for batch := range slices.Chunk(slices.DeleteFunc(ids, local), 256) {
		// Decode each row separately. A broken external payload must not
		// hide abandoned owners later in this batch or the next one.
		query := p.db.Model(&turnqueueschema.ChatPendingTurn{}).Select("session_id", "payload").
			Where("session_id IN ? AND position = ? AND started = ?", batch, 0, true)
		rows, err := query.Rows()
		if err != nil {
			return keys, errors.Join(firstErr, err)
		}
		for rows.Next() {
			var head turnqueueschema.ChatPendingTurn
			// Preserve the file serializer context from the row callback.
			if err := p.db.WithContext(query.Statement.Context).ScanRows(rows, &head); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if p.Abandoned(head.Payload) {
				keys = append(keys, head.SessionID)
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return keys, errors.Join(firstErr, err)
		}
	}
	return keys, firstErr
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
			release(true)
		}
	}
}
