package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// StopDiscardedInputs closes pre-recorded inputs withdrawn before dispatch.
// Ordinary waiters have no user row yet.
func (s *Records) StopDiscardedInputs(ctx context.Context, sessionID string, ids []string) error {
	return s.db.For(ctx).WithContext(ctx).Model(&models.SoloMessage{}).
		Where("session_id = ? AND role = ? AND id IN ?", sessionID, models.SoloMessageRoleUser, ids).
		Where("status IS NULL OR status = ?", models.SoloMessageStatusUnset).
		Update("status", models.SoloMessageStatusStopped).Error
}

func (s *Records) SessionsUsingSandbox(sandboxID uint) []string {
	var sessions []models.SoloSession
	s.connection().Where("sandbox_id = ?", sandboxID).Find(&sessions)
	ids := make([]string, 0, len(sessions))
	for _, session := range sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

// UnfinishedTurnStart permits observation only after the input was stored
// and before a final reply was committed. An attachment placeholder is not
// a completed reply, and must survive reconnection.
func (s *Records) UnfinishedTurnStart(sessionID, turnID string) (time.Time, error) {
	return unfinishedTurnStart(s.connection(), sessionID, turnID)
}

func unfinishedTurnStart(db *gorm.DB, sessionID, turnID string) (time.Time, error) {
	var user models.SoloMessage
	err := db.Select("created_at").Where("session_id = ? AND id = ? AND role = ?", sessionID, turnID, models.SoloMessageRoleUser).
		Where("status IS NULL OR status = ?", models.SoloMessageStatusUnset).
		Where("NOT EXISTS (?)", db.Model(&models.SoloMessage{}).Select("1").
			Where("session_id = ? AND turn_id = ? AND role = ? AND status <> ?", sessionID, turnID, models.SoloMessageRoleAssistant, models.SoloMessageStatusUnset)).
		Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return time.Time{}, nil
	}
	return user.CreatedAt, err
}

// StopPreparingInput persists cancellation before dispatch. A replaced
// worker must not overwrite a reply already settled by its successor.
func (s *Records) StopPreparingInput(sessionID, turnID string, claim ...string) error {
	return s.connection().Transaction(func(tx *gorm.DB) error {
		if err := lockTurnSession(tx, sessionID); err != nil {
			return err
		}
		if ok, err := s.ownsTurn(tx, sessionID, turnID, claim); err != nil {
			return err
		} else if !ok {
			return errors.New("turn ownership changed")
		}
		started, err := unfinishedTurnStart(tx, sessionID, turnID)
		if err != nil || started.IsZero() {
			return err
		}
		stopped := tx.Model(&models.SoloMessage{}).
			Where("session_id = ? AND id = ? AND role = ?", sessionID, turnID, models.SoloMessageRoleUser).
			Where("status IS NULL OR status = ?", models.SoloMessageStatusUnset).
			Update("status", models.SoloMessageStatusStopped)
		if stopped.Error != nil {
			return stopped.Error
		}
		if stopped.RowsAffected != 1 {
			return errors.New("handoff cancellation was not saved")
		}
		return nil
	})
}

// SettleInterruptedTurn closes a turn the restart cut off. It reports false
// when the turn never reached the transcript, so it can simply run again.
func (s *Records) SettleInterruptedTurn(sessionID, turnID string) (bool, error) {
	return s.SettleOwnedTurn(sessionID, turnID, "")
}

// SettleOwnedTurn checks the observer's claim before recording a lost operation.
func (s *Records) SettleOwnedTurn(sessionID, turnID, claim string) (bool, error) {
	var user models.SoloMessage
	db := s.connection()
	if err := db.First(&user, "id = ? AND session_id = ?", turnID, sessionID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if user.Role == models.SoloMessageRoleSystem || user.Status != models.SoloMessageStatusUnset {
		return true, nil
	}
	reason := prompts.Text(s.SessionLanguage(sessionID), prompts.StatusRestartStopped, nil)
	return true, db.Transaction(func(tx *gorm.DB) error {
		if err := lockTurnSession(tx, sessionID); err != nil {
			return err
		}
		if ok, err := s.ownsTurn(tx, sessionID, turnID, []string{claim}); err != nil || !ok {
			return err
		}
		return stopInterruptedTurn(tx, user, reason)
	})
}

// Delivery can save the assistant row before the Agent finishes. Settle that
// row in place so its ID, files and transcript position survive the restart.
func stopInterruptedTurn(tx *gorm.DB, user models.SoloMessage, reason string) error {
	updated := tx.Model(&models.SoloMessage{}).
		Where("session_id = ? AND role = ? AND turn_id = ?", user.SessionID, models.SoloMessageRoleAssistant, user.ID).
		Where("status = ? OR status IS NULL", models.SoloMessageStatusUnset).
		Updates(map[string]any{"status": models.SoloMessageStatusStopped, "error": reason})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected == 0 {
		// Preserve completed replies and the historical fallback for replies
		// written before turn IDs were recorded.
		var replies int64
		err := tx.Model(&models.SoloMessage{}).
			Where("session_id = ? AND role = ?", user.SessionID, models.SoloMessageRoleAssistant).
			Where("turn_id = ? OR ((turn_id = '' OR turn_id IS NULL) AND created_at >= ?)", user.ID, user.CreatedAt).
			Count(&replies).Error
		if err != nil || replies > 0 {
			return err
		}
		reply := models.SoloMessage{
			ID: "reply:" + user.ID, SessionID: user.SessionID, TurnID: user.ID, ContextID: user.ContextID,
			Role: models.SoloMessageRoleAssistant, Status: models.SoloMessageStatusStopped, Error: reason,
		}
		if err := tx.Create(&reply).Error; err != nil {
			return err
		}
	}
	return tx.Model(&models.SoloMessage{}).
		Where("id = ? AND session_id = ?", user.ID, user.SessionID).
		Update("status", models.SoloMessageStatusStopped).Error
}
