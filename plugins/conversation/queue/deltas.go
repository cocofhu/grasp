package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

// DeltaStore is scoped to one installation. SQL orders references alongside
// control and delivery frames. Only the temporary store holds the envelopes.
type DeltaStore interface {
	Enabled() bool
	PutDelta(context.Context, string, string, int, []byte) error
	ReadDeltas(context.Context, string, string, int, int) ([][]byte, error)
}

func (p *PendingStore) WithDeltas(d DeltaStore) *PendingStore {
	writer := p.writer()
	if d != nil && d.Enabled() {
		writer.deltas = d
	}
	return writer
}

var errDeltaGap = errors.New("missing or invalid turn delta")

// PublishDelta accepts only the next original position. The caller may
// acknowledge it to the worker only after both staging and publication.
func (s *Stream) PublishDelta(turn string, raw json.RawMessage, position int) bool {
	_, ok := s.CommitDelta(turn, raw, position)
	return ok
}

// CommitDelta returns the envelope actually published to subscribers. A
// checkpoint can redact a tool event, and a retry can recover a prior commit.
func (s *Stream) CommitDelta(turn string, raw json.RawMessage, position int) (json.RawMessage, bool) {
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	if s.journal == nil || turn == "" || position < 1 {
		return nil, false
	}
	if position == s.position+1 {
		ev := Event{Delta: true, Type: FrameAcp, TurnID: turn, Data: append(json.RawMessage(nil), raw...), Position: position}
		if !s.publishDurable(ev, KeepAppend) {
			return nil, false
		}
	}
	if s.turnID != turn || position > s.position {
		return nil, false
	}
	// Normally the last entry. Interleaved control frames have no position.
	for _, frame := range slices.Backward(s.turn) {
		if ev := frame.ev; ev.Delta && ev.Position == position && ev.TurnID == turn {
			return ev.Data, true
		}
	}
	return nil, false
}

// TurnPrefix reconstructs the confirmed prefix after a transport loss or
// lease transfer. The position comes from the journal, never from frame count.
func (s *Stream) TurnPrefix(ctx context.Context, turn string) (int, []json.RawMessage, error) {
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	if s.journal != nil {
		if err := s.catchUpLocked(ctx, nil); err != nil {
			return 0, nil, err
		}
	}
	if s.turnID != turn {
		return 0, nil, nil
	}
	var prefix []json.RawMessage
	position := 0
	for _, f := range s.turn {
		if !f.ev.Delta {
			continue
		}
		if f.ev.TurnID != turn || f.ev.Position != position+1 {
			return 0, nil, errDeltaGap
		}
		prefix = append(prefix, f.ev.Data)
		position = f.ev.Position
	}
	if position != s.position {
		return 0, nil, errDeltaGap
	}
	return position, prefix, nil
}

// A new lease for the same operation must retain the old cursor mapping.
// A new turn still compacts the previous journal.
func (j *journal) continues(tx *gorm.DB, turn string) (bool, error) {
	if j.store.deltas == nil {
		return false, nil
	}
	var rows []turnqueueschema.ChatStreamFrame
	order := clause.OrderByColumn{Column: clause.Column{Name: "cursor"}}
	err := tx.Where("session_id = ?", j.key).Order(order).Limit(1).Find(&rows).Error
	if err != nil || len(rows) == 0 || Keep(rows[0].Kind) != KeepBegin {
		return false, err
	}
	var begin Event
	if err := json.Unmarshal(rows[0].Body, &begin); err != nil {
		return false, err
	}
	return begin.TurnID == turn, nil
}

func (j *journal) prepareReference(ctx context.Context, tx *gorm.DB, row turnqueueschema.ChatExecution, ref *Event, keep Keep) error {
	if keep == KeepBegin {
		continued, err := j.continues(tx, row.TurnID)
		ref.Continued = continued
		return err
	}
	if !ref.Delta {
		return nil
	}
	ev := *ref
	ev.Seq = int(row.Cursor)
	if j.store.deltas == nil {
		// A single-process profile can reconcile a lost commit response
		// from this in-flight frame. It never writes the body to SQL.
		j.local = &ev
		return nil
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return j.store.deltas.PutDelta(ctx, j.key, ev.TurnID, ev.Position, body)
}

func (s *Stream) deliverReferences(ctx context.Context, refs []Event) error {
	if len(refs) == 0 {
		return nil
	}
	j, first := s.journal, refs[0]
	if j.store.deltas == nil {
		if len(refs) != 1 || j.local == nil || j.local.Seq != first.Seq || j.local.TurnID != first.TurnID {
			return errDeltaGap
		}
		return s.deliverDelta(*j.local)
	}
	last := refs[len(refs)-1]
	if first.TurnID != s.turnID || first.Position != s.position+1 || last.Position-first.Position != len(refs)-1 {
		return errDeltaGap
	}
	data, readErr := j.store.deltas.ReadDeltas(ctx, j.key, first.TurnID, first.Position, last.Position)
	for i, raw := range data {
		var ev Event
		if i >= len(refs) || json.Unmarshal(raw, &ev) != nil || !matchesReference(ev, refs[i]) {
			return errDeltaGap
		}
		if err := s.deliverDelta(ev); err != nil {
			return err
		}
	}
	if readErr != nil {
		return readErr
	}
	if len(data) != len(refs) {
		return errDeltaGap
	}
	return nil
}

func matchesReference(ev, ref Event) bool {
	return ev.Seq == ref.Seq && ev.Position == ref.Position && ev.TurnID == ref.TurnID && ev.Epoch == ref.Epoch
}

func (s *Stream) deliverDelta(ev Event) error {
	if !ev.Delta || ev.Type != FrameAcp || ev.TurnID != s.turnID || ev.Position != s.position+1 || ev.Seq <= s.LastSeq() || len(ev.Data) == 0 {
		return errDeltaGap
	}
	s.deliver(ev, KeepAppend, true)
	return nil
}

// A peer can observe terminal compaction before it has read the final batch.
// Recover the suffix for an active viewer with the original WS sequences.
func (s *Stream) drainTail(ctx context.Context, end Event) error {
	j := s.journal
	for s.position < end.Tail {
		last := min(s.position+256, end.Tail)
		data, err := j.store.deltas.ReadDeltas(ctx, j.key, end.TurnID, s.position+1, last)
		for _, raw := range data {
			var ev Event
			if json.Unmarshal(raw, &ev) != nil || ev.Seq >= end.Seq {
				return errDeltaGap
			}
			if err := s.deliverDelta(ev); err != nil {
				return err
			}
		}
		if err != nil {
			return err
		}
		if s.position != last {
			return errDeltaGap
		}
	}
	return nil
}
