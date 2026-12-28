package turnqueue

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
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
		// without dispatching or attempting another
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

// Claims coordinates independent submissions through database leases.
func (p *PendingStore) Claims() *Reservations {
	if !p.enabled() {
		return nil
	}
	store, err := filestore.FromDB(p.db)
	if err != nil {
		return nil
	}
	return &Reservations{db: p.db, files: store}
}

// The edit router and transcript writers must address the exact same
// activation. Neither an empty token nor a misplaced row conveys ownership.
func readActiveClaim(tx *gorm.DB, sessionID, turnID string) (string, error) {
	claim, err := readHeadClaim(tx.Session(&gorm.Session{}), sessionID, turnID)
	if err != nil {
		return "", err
	}
	return claim, requireExecution(tx, sessionID, turnID, claim, false)
}

func readHeadClaim(tx *gorm.DB, sessionID, turnID string) (string, error) {
	var row turnqueueschema.ChatPendingTurn
	err := tx.Select("activation_claim, activation_digest, payload AS payload_ref").Where("session_id = ? AND id = ? AND position = ? AND started = ?", sessionID, turnID, 0, true).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrQueueReplaced
	}
	if err != nil {
		return "", err
	}
	if row.ActivationClaim == "" {
		return "", ErrQueueReplaced
	}
	if row.PayloadRef != filestore.Prefix+filestore.Bytes+"/"+row.ActivationDigest {
		return "", ErrQueueReplaced
	}
	return row.ActivationClaim, nil
}

func activationClaim(turn PendingTurn) (claim, digest string) {
	var head struct{ ID, Claim string }
	if !turn.Started || turn.ID == "" || json.Unmarshal(turn.Payload, &head) != nil || head.ID != turn.ID || head.Claim == "" {
		return "", ""
	}
	return head.Claim, fmt.Sprintf("%x", sha256.Sum256(turn.Payload))
}

// ErrClaimMissing means the observed activation has no execution record.
// Its worker may have retired since the FIFO was read.
var ErrClaimMissing = errors.New("queue activation claim not found")

// Missing execution records and database failures never authorize takeover.
func (p *PendingStore) Abandoned(payload []byte) (bool, error) {
	claim := claimOf(payload)
	if !p.enabled() || claim == "" {
		return false, errors.New("queue activation has no owner")
	}
	var expired bool
	err := p.db.Model(&turnqueueschema.ChatExecution{}).Select("expires_at <= "+clockMillis(p.db)).Where("claim = ?", claim).Row().Scan(&expired)
	if errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("%w: %w", ErrClaimMissing, err)
	}
	return expired, err
}

// Discovery needs only the expiry index. A damaged file in one session cannot
// prevent discovery in others. Recovery verifies the selected FIFO again.
func (p *PendingStore) AbandonedSessions(local func(string) bool) ([]string, error) {
	if !p.enabled() {
		return nil, nil
	}
	// Bind one database timestamp so PostgreSQL can use the expiry index.
	// The takeover transaction checks the live clock again under lock.
	now, err := databaseMillis(p.db)
	if err != nil {
		return nil, err
	}
	var ids, keys []string
	if err := p.db.Model(&turnqueueschema.ChatExecution{}).Where("claim IS NOT NULL AND expires_at <= ?", now).Pluck("session_id", &ids).Error; err != nil {
		return nil, err
	}
	for _, id := range ids {
		if local == nil || !local(id) {
			keys = append(keys, id)
		}
	}
	return keys, nil
}
