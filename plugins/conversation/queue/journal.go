package turnqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	turnqueueschema "github.com/cocofhu/grasp/plugins/conversation/queue/schema"
)

// A stream has one writer per execution. Viewers on other nodes tail the
// same ordered log. Reconstructed snapshots are ephemeral and never echoed.
type journal struct {
	store *PendingStore
	key   string
	last  *executionToken
}

// Bind installs durable replay before publishing the first frame.
func (s *Stream) Bind(store *PendingStore, key string) {
	if store.enabled() {
		s.journal = &journal{store: store, key: key}
	}
}

func (s *Stream) publishDurable(ev Event, keep Keep) {
	if keep == KeepNone || keep == KeepFinal {
		ev.Seq = -1
		s.deliver(ev, keep, true)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := s.journal.append(ctx, &ev, keep)
	if err != nil {
		if !errors.Is(err, ErrQueueReplaced) {
			log.Warn().Err(err).Msg("conversation: event publication failed")
		}
		return
	}
	s.deliver(ev, keep, true)
}

func (j *journal) append(ctx context.Context, ev *Event, keep Keep) error {
	token := j.store.owner.Load()
	if keep == KeepEnd {
		token = j.last
	}
	if token == nil || token.key != j.key {
		return ErrQueueReplaced
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	err = j.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row turnqueueschema.ChatExecution
		q := execution(tx, j.key).Clauses(clause.Locking{Strength: "UPDATE"}).Where("epoch = ?", token.epoch)
		if keep == KeepEnd {
			// Completion is published after the terminal FIFO edit retires
			// this epoch. A new owner supersedes the old terminal frame.
			q = q.Where("claim IS NULL")
		} else {
			q = q.Where("claim = ?", token.claim)
		}
		if err := q.Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrQueueReplaced
			}
			return err
		}
		// Check time in a new statement after taking the row lock. MySQL
		// evaluates CURRENT_TIMESTAMP before waiting for a conflicting writer.
		write := execution(tx, j.key)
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
		if keep == KeepBegin || keep == KeepEnd {
			if err := tx.Where("session_id = ?", j.key).Delete(&turnqueueschema.ChatStreamFrame{}).Error; err != nil {
				return err
			}
		}
		ev.Seq = int(row.Cursor)
		return tx.Create(&turnqueueschema.ChatStreamFrame{SessionID: j.key, Cursor: row.Cursor + 1, Kind: int(keep), Body: body}).Error
	})
	if err == nil {
		j.last = token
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
	j := s.journal
	if j == nil {
		return nil
	}
	s.emitMu.Lock()
	defer s.emitMu.Unlock()
	const batch = 256
	for {
		from := s.LastSeq() + 1
		var rows []turnqueueschema.ChatStreamFrame
		err := j.store.db.WithContext(ctx).Where("session_id = ?", j.key).Where(clause.Gt{Column: clause.Column{Name: "cursor"}, Value: from}).Order(clause.OrderByColumn{Column: clause.Column{Name: "cursor"}}).Limit(batch).Find(&rows).Error
		if err != nil {
			return err
		}
		for _, row := range rows {
			var ev Event
			if err := json.Unmarshal(row.Body, &ev); err != nil {
				return fmt.Errorf("decode stream cursor %d: %w", row.Cursor, err)
			}
			ev.Seq = int(row.Cursor) - 1
			s.deliver(ev, Keep(row.Kind), true)
		}
		if len(rows) < batch {
			return nil
		}
	}
}
