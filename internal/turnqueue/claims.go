package turnqueue

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/storage/filestore"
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
	if !held && s.releaseClaim != nil && errors.Is(err, errCommitUnverified) {
		// The new activation might already be durable. Yield to recovery
		// with its marker intact, without dispatching or attempting another
		// activation against the previous snapshot.
		s.releaseClaim(false)
		s.releaseClaim = nil
		return errors.Join(ErrQueueReplaced, err)
	}
	// A failed edit preserves the previous owner, except when the
	// conditional write established that another controller took over.
	keep := started
	if err != nil {
		keep = held && !errors.Is(err, ErrQueueReplaced)
	}
	if !keep && s.releaseClaim != nil {
		s.releaseClaim(!errors.Is(err, errClaimPublished))
		s.releaseClaim = nil
	}
	return err
}

var errClaimPublished = fmt.Errorf("active claim still published: %w", ErrQueueReplaced)

// A committed edit may change the tail or dispatch checkpoint without
// replacing the owner. When the old snapshot loses its fence in this case,
// recovery still needs evidence that the current worker exited.
func snapshotConflict(rows []turnqueueschema.ChatPendingTurn, expected, proposed []PendingTurn) error {
	if len(proposed) > 0 && proposed[0].Started {
		expected = proposed
	}
	if len(rows) == 0 || !rows[0].Started || len(expected) == 0 || !expected[0].Started || rows[0].ID != expected[0].ID {
		return ErrQueueReplaced
	}
	var current, previous struct{ Claim string }
	if json.Unmarshal(rows[0].Payload, &current) != nil || json.Unmarshal(expected[0].Payload, &previous) != nil ||
		current.Claim == "" || current.Claim == previous.Claim {
		return errClaimPublished
	}
	return ErrQueueReplaced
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

// The edit router and transcript writers must address the exact same
// activation. Neither an empty token nor a misplaced row conveys ownership.
func readActiveClaim(tx *gorm.DB, sessionID, turnID string) (string, error) {
	var row turnqueueschema.ChatPendingTurn
	err := tx.Select("payload").Where("session_id = ? AND id = ? AND position = ? AND started = ?", sessionID, turnID, 0, true).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrQueueReplaced
	}
	if err != nil {
		return "", err
	}
	var head struct{ ID, Claim string }
	if err := json.Unmarshal(row.Payload, &head); err != nil {
		return "", err
	}
	if head.ID == "" || head.ID != turnID || head.Claim == "" {
		return "", ErrQueueReplaced
	}
	return head.Claim, nil
}

// Abandoned authorizes takeover only on positive evidence of process exit.
// A missing marker, unreadable payload or unavailable lock service leaves the
// activation unresolved on startup as well as during periodic discovery.
func (p *PendingStore) Abandoned(payload []byte) (bool, error) {
	var head struct{ Claim string }
	if err := json.Unmarshal(payload, &head); err != nil {
		return false, fmt.Errorf("invalid queue activation: %w", err)
	}
	if head.Claim == "" {
		return false, errors.New("queue activation has no claim")
	}
	claims := p.Claims()
	if claims == nil {
		return false, errors.New("queue claim store unavailable")
	}
	return claims.ClaimAbandoned(head.Claim)
}

// AbandonedSessions avoids reading any payload bytes for local workers.
// Bounded batches query only active heads belonging to other controllers.
func (p *PendingStore) AbandonedSessions(local func(string) bool) ([]string, error) {
	if !p.enabled() {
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
			abandoned, err := p.Abandoned(head.Payload)
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("session %s: %w", head.SessionID, err)
			}
			if abandoned {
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
