package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

func compactEvents(event Compaction) []json.RawMessage {
	raw, _ := json.Marshal(event)
	return []json.RawMessage{raw}
}

func compactEvent(row models.SoloMessage) (event Compaction) {
	if row.Status == models.SoloMessageStatusContextCompact && len(row.Events) == 1 {
		_ = json.Unmarshal(row.Events[0], &event)
	}
	if event.Type != compactionEvent || event.OpID != row.ID {
		return Compaction{}
	}
	return event
}

// BeginCompaction commits a unique operation before the worker contacts the
// sandbox. Duplicate deliveries never send a second native command.
func (s *Records) BeginCompaction(ctx context.Context, id string, change api.ContextChange, started time.Time) (*models.SoloSession, bool, error) {
	var row models.SoloSession
	var dispatch bool
	err := s.connection().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND status IN ?", id, []models.SoloStatus{models.SoloStatusStarting, models.SoloStatusRunning}).Take(&row).Error; err != nil {
			return err
		}
		var history int64
		q := tx.Model(&models.SoloMessage{}).Where("session_id = ? AND role = ?", id, models.SoloMessageRoleUser)
		if row.ContextID == "" {
			q = q.Where("context_id = '' OR context_id IS NULL")
		} else {
			q = q.Where("context_id = ?", row.ContextID)
		}
		if err := q.Limit(1).Count(&history).Error; err != nil {
			return err
		}
		ev := Compaction{Type: compactionEvent, OpID: change.TurnID, Mode: compactNative, State: compactRunning, Revision: 1}
		if history == 0 || row.ContextResetPending == models.ContextCommandNew {
			ev.State = compactSkipped
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.SoloMessage{
			ID: change.TurnID, TurnID: change.TurnID, SessionID: id, ContextID: row.ContextID, Role: models.SoloMessageRoleSystem,
			Status: models.SoloMessageStatusContextCompact, Content: change.Text, Events: compactEvents(ev),
		})
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		dispatch = ev.State == compactRunning
		return tx.Model(&models.SoloSession{}).Where("id = ?", id).Update("last_active_at", started).Error
	})
	return &row, dispatch, err
}

// RunningCompaction is used only when restoring an interrupted queue entry.
func (s *Records) RunningCompaction(id, turn string) (bool, error) {
	var row models.SoloMessage
	err := s.connection().Select("id", "status", "events").Where("session_id = ? AND id = ? AND status = ?", id, turn, models.SoloMessageStatusContextCompact).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return compactEvent(row).State == compactRunning, err
}

func updateCompact(tx *gorm.DB, row models.SoloMessage, ev Compaction) error {
	return tx.Model(&models.SoloMessage{}).Where("id = ? AND session_id = ?", row.ID, row.SessionID).
		Select("Events").Updates(&models.SoloMessage{Events: compactEvents(ev)}).Error
}

// FinishCompaction only advances running records. A fallback is scheduled
// atomically with its marker. It never overwrites a pending /new.
func (s *Records) FinishCompaction(id, turn string, result Compaction) error {
	return s.connection().Transaction(func(tx *gorm.DB) error {
		var session models.SoloSession
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("context_id", "context_reset_pending").Take(&session, "id = ?", id).Error; err != nil {
			return err
		}
		var marker models.SoloMessage
		if err := tx.Take(&marker, "id = ? AND session_id = ?", turn, id).Error; err != nil {
			return err
		}
		ev := compactEvent(marker)
		if ev.State != compactRunning {
			return nil
		}
		ev.Revision++
		ev.State = result.State
		ev.BeforeTokens, ev.AfterTokens, ev.Trimmed = result.BeforeTokens, result.AfterTokens, result.Trimmed
		if result.State == CompactUnsupported {
			ev.Mode, ev.State = compactExcerpt, compactPending
			if session.ContextID != marker.ContextID || session.ContextResetPending == models.ContextCommandNew {
				ev.State = compactSuperseded
			} else {
				if session.ContextResetPending == models.ContextCommandCompact {
					if err := finishExcerpt(tx, id, turn, compactSuperseded); err != nil {
						return err
					}
				}
				if err := tx.Model(&models.SoloSession{}).Where("id = ?", id).Update("context_reset_pending", models.ContextCommandCompact).Error; err != nil {
					return err
				}
			}
		}
		return updateCompact(tx, marker, ev)
	})
}

// Legacy markers have no structured event and keep their historical display.
func finishExcerpt(tx *gorm.DB, id, exclude string, state CompactionState) error {
	var row models.SoloMessage
	err := tx.Select("id", "session_id", "status", "events").Where("session_id = ? AND status = ? AND id <> ?", id, models.SoloMessageStatusContextCompact, exclude).
		Order("created_at DESC, id DESC").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	ev := compactEvent(row)
	if ev.Mode != compactExcerpt || ev.State != compactPending {
		return nil
	}
	ev.State = state
	ev.Revision++
	return updateCompact(tx, row, ev)
}
