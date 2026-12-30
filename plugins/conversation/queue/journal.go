package turnqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// Execution events and committed deliveries share the same ordered log.
// Reconstructed snapshots are ephemeral and never echoed.
type journal struct {
	prepareAcp func(context.Context, json.RawMessage) (json.RawMessage, error)
	store      *PendingStore
	key        string
	last       *executionToken
	pendingAck *Event
	begin      *Event
	local      *Event
}

// Bind installs durable replay before publishing the first frame.
func (s *Stream) Bind(store *PendingStore, key string) {
	if store.enabled() {
		s.journal = &journal{store: store, key: key}
	}
}

// PrepareAcp installs the active reader's checkpoint and redaction step.
// An ordered publisher can reach the journal before the transcript callback.
// Both paths must agree on the envelope and neither may advance past a failed
// checkpoint. The hook runs synchronously under emitMu and must not emit.
func (s *Stream) PrepareAcp(prepare func(context.Context, json.RawMessage) (json.RawMessage, error)) {
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	if s.journal != nil {
		s.journal.prepareAcp = prepare
	}
}

func (s *Stream) publishDurable(ev Event, keep Keep) bool {
	if keep == KeepNone || keep == KeepFinal {
		ev.Seq = -1
		s.deliver(ev, keep, true)
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	j := s.journal
	if err := s.preparePublication(ctx, &ev, keep); err != nil {
		return false
	}
	err := j.append(ctx, &ev, keep)
	if keep == KeepBegin && err != nil && !errors.Is(err, ErrQueueReplaced) && ctx.Err() == nil {
		err = j.append(ctx, &ev, keep)
	}
	if err != nil {
		if !errors.Is(err, ErrQueueReplaced) {
			if keep == KeepBegin {
				j.begin = &ev
			}
			log.Warn().Err(err).Msg("conversation: event publication failed")
		}
		return false
	}
	// A remote delivery can commit between two local publications.
	if ev.Continued || (keep == KeepAppend || keep == KeepPhase) && ev.Seq > s.LastSeq()+1 {
		if err := s.catchUpLocked(ctx, nil); err != nil {
			// The writer will retry this position. Reconcile the committed
			// cursor before appending, just as for a lost commit reply.
			if ev.Position > 0 {
				j.pendingAck = &ev
			}
			return false
		}
		return true
	}
	s.deliver(ev, keep, true)
	return true
}

func (s *Stream) preparePublication(ctx context.Context, ev *Event, keep Keep) error {
	j := s.journal
	if keep == KeepBegin || keep == KeepEnd {
		j.begin = nil
	}
	if begin := j.begin; begin != nil {
		if err := j.append(ctx, begin, KeepBegin); err != nil {
			return err
		}
		j.begin = nil
		if begin.Continued {
			if err := s.catchUpLocked(ctx, nil); err != nil {
				return err
			}
		} else {
			s.deliver(*begin, KeepBegin, true)
		}
	}
	if ev.Delta && (ev.TurnID != s.turnID || ev.Position != s.position+1) {
		return errDeltaGap
	}
	if ev.Type == FrameAcp && j.prepareAcp != nil {
		data, err := j.prepareAcp(ctx, ev.Data)
		if err != nil {
			return err
		}
		ev.Data = data
	}
	// The terminal edit has retired the claim. Drain any last deliveries
	// committed before retirement, while the journal still contains them.
	if keep == KeepEnd && j.last != nil {
		if err := s.catchUpLocked(ctx, nil); err != nil {
			return err
		}
		ev.TurnID, ev.Tail = s.turnID, s.position
		j.local = nil
	}
	return nil
}

// AppendDeliveryFrame runs after OwnsTurn in the receipt transaction. Its
// cursor, file, and transcript are committed together or all rolled back.
func AppendDeliveryFrame(tx *gorm.DB, key, turn, claim string, file attachments.ArtifactAttachment) error {
	var row turnqueueschema.ChatExecution
	err := frameExecution(tx, key).
		Where("turn_id = ? AND claim = ?", turn, claim).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrQueueReplaced
	}
	if err != nil {
		return err
	}
	ev := Event{Type: FrameSession, Event: EventArtifact, TurnID: turn, Epoch: row.Epoch,
		Payload: map[string]any{"userMsgId": turn, "file": file}}
	return writeFrame(tx, row, &ev, KeepAppend)
}

// Keep grant data out of the per-frame read. The owner and lease predicates
// still run on the locked execution row, including the post-lock time check.
func frameExecution(tx *gorm.DB, key string) *gorm.DB {
	return execution(tx, key).Select("SessionID", "TurnID", "Epoch", "Cursor").
		Clauses(clause.Locking{Strength: "UPDATE"})
}

func (j *journal) lockExecution(tx *gorm.DB, token *executionToken, keep Keep) (turnqueueschema.ChatExecution, error) {
	var row turnqueueschema.ChatExecution
	q := frameExecution(tx, j.key).Where("epoch = ?", token.epoch)
	if keep == KeepEnd {
		// Completion is published after the terminal FIFO edit retires
		// this epoch. A new owner supersedes the old terminal frame.
		q = q.Where("claim IS NULL")
	} else {
		q = q.Where("claim = ?", token.claim)
	}
	if err := q.Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return row, ErrQueueReplaced
		}
		return row, err
	}

	return row, nil
}

// Advance the cursor and replace any compacted range in one transaction.
func writeFrame(tx *gorm.DB, row turnqueueschema.ChatExecution, ev *Event, keep Keep) error {
	reference := *ev
	if ev.Delta {
		reference.Data = nil
	}
	body, err := json.Marshal(reference)
	if err != nil {
		return err
	}
	// Check time in a new statement after taking the row lock. MySQL
	// evaluates CURRENT_TIMESTAMP before waiting for a conflicting writer.
	write := execution(tx, row.SessionID)
	if keep != KeepEnd {
		write = write.Where("expires_at > " + clockMillis(tx))
	}
	changed := write.UpdateColumn("cursor", row.Cursor+1)
	if changed.Error != nil {
		return changed.Error
	}
	if changed.RowsAffected != 1 {
		return ErrQueueReplaced
	}
	if keep == KeepBegin && !ev.Continued || keep == KeepEnd {
		if err := tx.Where("session_id = ?", row.SessionID).Delete(&turnqueueschema.ChatStreamFrame{}).Error; err != nil {
			return err
		}
	}
	ev.Seq = int(row.Cursor)
	return requireRows(tx.Create(&turnqueueschema.ChatStreamFrame{SessionID: row.SessionID, Cursor: row.Cursor + 1, Kind: int(keep), Body: body}), 1)
}

func (j *journal) append(ctx context.Context, ev *Event, keep Keep) error {
	token := j.store.owner.Load()
	if keep == KeepEnd {
		token = j.last
	}
	if token == nil || token.key != j.key {
		return ErrQueueReplaced
	}
	var staged bool
	err := j.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, err := j.lockExecution(tx, token, keep)
		if err != nil {
			return err
		}
		if ev.Delta && ev.TurnID != row.TurnID {
			return ErrQueueReplaced
		}
		ev.Epoch = row.Epoch
		if keep != KeepEnd {
			ev.TurnID = row.TurnID
		}
		if found, err := j.committed(tx, ev); err != nil || found {
			return err
		}
		if err := j.prepareReference(ctx, tx, row, ev, keep); err != nil {
			return err
		}
		err = writeFrame(tx, row, ev, keep)
		staged = err == nil
		return err
	})
	if err != nil && staged && (keep == KeepBegin || ev.Position > 0) {
		j.pendingAck = ev
	}
	if err == nil {
		j.last = token
		if keep == KeepBegin || keep == KeepEnd || ev.Position > 0 {
			j.pendingAck = nil
		}
		if j.store.wake != nil {
			j.store.wake.Notify(j.key)
		}
	}
	return err
}

// CatchUp follows commits, never Redis sequence numbers. A reader may see
// a compacted range; its first frame is then a fresh begin or a terminal
// notification. Do not advance past a corrupt or unreadable frame.
func (s *Stream) CatchUp(ctx context.Context) error {
	return s.CatchUpQueue(ctx, nil)
}

// CatchUpQueue translates peer control frames into this observer's FIFO
// generation. Only the journal sequence, not a process counter, spans hosts.
func (s *Stream) CatchUpQueue(ctx context.Context, local func() Snapshot) error {
	if s.journal == nil {
		return nil
	}
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	return s.catchUpLocked(ctx, local)
}

func (s *Stream) catchUpLocked(ctx context.Context, local func() Snapshot) error {
	j := s.journal
	const batch = 256
	for {
		from := s.LastSeq() + 1
		var rows []turnqueueschema.ChatStreamFrame
		err := j.store.db.WithContext(ctx).Where("session_id = ?", j.key).Where(clause.Gt{Column: clause.Column{Name: "cursor"}, Value: from}).Order(clause.OrderByColumn{Column: clause.Column{Name: "cursor"}}).Limit(batch).Find(&rows).Error
		if err != nil {
			return err
		}
		if err := s.replayRows(ctx, rows, local); err != nil {
			return err
		}
		if len(rows) < batch {
			return nil
		}
	}
}

// Read each run of managed positions in one Redis round trip. Flush it
// before any intervening control or file event to preserve the WS order.
func (s *Stream) replayRows(ctx context.Context, rows []turnqueueschema.ChatStreamFrame, local func() Snapshot) error {
	var refs []Event
	for _, row := range rows {
		var ev Event
		if err := json.Unmarshal(row.Body, &ev); err != nil {
			return fmt.Errorf("decode stream cursor %d: %w", row.Cursor, err)
		}
		if local != nil && ev.Type == FrameSession && ev.Payload != nil {
			if _, ok := ev.Payload["sessionGeneration"]; ok {
				sn := local()
				ev.Payload["sessionGeneration"], ev.Payload["revision"] = sn.SessionGeneration, sn.Revision
			}
		}
		ev.Seq = int(row.Cursor) - 1
		if ev.Delta {
			refs = append(refs, ev)
			continue
		}
		if err := s.deliverReferences(ctx, refs); err != nil {
			return err
		}
		refs = refs[:0]
		keep := Keep(row.Kind)
		if keep == KeepEnd && ev.TurnID == s.turnID && s.journal.store.deltas != nil {
			if err := s.drainTail(ctx, ev); err != nil {
				return err
			}
		}
		s.deliver(ev, keep, true)
	}
	return s.deliverReferences(ctx, refs)
}

// A failed commit reply or local catch-up can leave a durable frame without
// an acknowledgement. Verify its exact cursor under the execution lock.
func (j *journal) committed(tx *gorm.DB, ev *Event) (bool, error) {
	prev := j.pendingAck
	if prev == nil || prev.Event != ev.Event || prev.Position != ev.Position || prev.Epoch != ev.Epoch || prev.TurnID != ev.TurnID {
		return false, nil
	}
	var row turnqueueschema.ChatStreamFrame
	err := tx.Where(map[string]any{"session_id": j.key, "cursor": prev.Seq + 1}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var saved Event
	if err := json.Unmarshal(row.Body, &saved); err != nil {
		return false, err
	}
	if saved.Position != prev.Position || saved.Epoch != prev.Epoch || saved.TurnID != prev.TurnID ||
		saved.Type != prev.Type || saved.Event != prev.Event || saved.Delta != prev.Delta {
		return false, nil
	}
	if ev.Delta {
		*ev = *prev
		return true, nil
	}
	// writeFrame marshals RawMessage inside Event. Compare the same wire
	// encoding, including whitespace compaction, HTML escapes and null.
	expected, err := json.Marshal(ev.Data)
	if err != nil || !bytes.Equal(saved.Data, expected) {
		return false, ErrQueueReplaced
	}
	ev.Seq = prev.Seq
	return true, nil
}

// MatchesActivation verifies the replay buffer against a live FIFO head.
func (s *Stream) MatchesActivation(ctx context.Context, head PendingTurn) (bool, error) {
	j := s.journal
	if j == nil {
		return true, nil
	}
	epoch, err := j.store.ActiveEpoch(ctx, j.key, head.ID, claimOf(head.Payload))
	if errors.Is(err, ErrQueueReplaced) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turnID == head.ID && s.epoch == epoch, nil
}
