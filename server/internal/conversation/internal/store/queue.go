package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
)

// StopDiscardedInputs settles pre-recorded handoffs and turns abandoned when
// a session ended. The caller holds the FIFO lock in this transaction.
func (s *Records) StopDiscardedInputs(ctx context.Context, sessionID string, ids []string) error {
	db := s.db.For(ctx).WithContext(ctx)
	completed := db.Model(&conversationschema.ConversationMessage{}).Select("turn_id").
		Where("session_id = ? AND role = ? AND turn_id IN ? AND status <> ?", sessionID, models.ConversationMessageRoleAssistant, ids, models.ConversationMessageStatusUnset)
	var unfinished []string
	err := db.Model(&conversationschema.ConversationMessage{}).
		Where("session_id = ? AND role = ? AND id IN ?", sessionID, models.ConversationMessageRoleUser, ids).
		Where("status IS NULL OR status = ?", models.ConversationMessageStatusUnset).
		Where("id NOT IN (?)", completed).Pluck("id", &unfinished).Error
	if err != nil || len(unfinished) == 0 {
		return err
	}
	return db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ?", sessionID).
		Where("(role = ? AND id IN ?) OR (role = ? AND turn_id IN ?)", models.ConversationMessageRoleUser, unfinished, models.ConversationMessageRoleAssistant, unfinished).
		Where("status IS NULL OR status = ?", models.ConversationMessageStatusUnset).
		Update("status", models.ConversationMessageStatusStopped).Error
}

func (s *Records) SessionsUsingSandbox(sandboxID uint) []string {
	var sessions []conversationschema.Conversation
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
	var user conversationschema.ConversationMessage
	err := db.Select("created_at").Where("session_id = ? AND id = ? AND role = ?", sessionID, turnID, models.ConversationMessageRoleUser).
		Where("status IS NULL OR status = ?", models.ConversationMessageStatusUnset).
		Where("NOT EXISTS (?)", db.Model(&conversationschema.ConversationMessage{}).Select("1").
			Where("session_id = ? AND turn_id = ? AND role = ? AND status <> ?", sessionID, turnID, models.ConversationMessageRoleAssistant, models.ConversationMessageStatusUnset)).
		Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return time.Time{}, nil
	}
	return user.CreatedAt, err
}

// StopPreparingInput persists cancellation before dispatch. A replaced
// worker must not overwrite a reply already settled by its successor.
func (s *Records) StopPreparingInput(sessionID, turnID string, claim string) error {
	return s.connection().Transaction(func(tx *gorm.DB) error {
		if err := lockTurnSession(tx, sessionID); err != nil {
			return err
		}
		if err := s.checkTurn(tx, sessionID, turnID, claim); err != nil {
			return err
		}
		started, err := unfinishedTurnStart(tx, sessionID, turnID)
		if err != nil || started.IsZero() {
			return err
		}
		stopped := tx.Model(&conversationschema.ConversationMessage{}).
			Where("session_id = ? AND id = ? AND role = ?", sessionID, turnID, models.ConversationMessageRoleUser).
			Where("status IS NULL OR status = ?", models.ConversationMessageStatusUnset).
			Update("status", models.ConversationMessageStatusStopped)
		if stopped.Error != nil {
			return stopped.Error
		}
		if stopped.RowsAffected != 1 {
			return errors.New("handoff cancellation was not saved")
		}
		return nil
	})
}

// SettleOwnedTurn checks the observer's claim before recording a lost operation.
// It reports false when the turn never reached the transcript.
func (s *Records) SettleOwnedTurn(sessionID, turnID, claim string) (bool, error) {
	var user conversationschema.ConversationMessage
	db := s.connection()
	if err := db.First(&user, "id = ? AND session_id = ?", turnID, sessionID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if user.Role == models.ConversationMessageRoleSystem || user.Status != models.ConversationMessageStatusUnset {
		return true, nil
	}
	reason := prompts.Text(s.SessionLanguage(sessionID), prompts.StatusRestartStopped, nil)
	return true, db.Transaction(func(tx *gorm.DB) error {
		if err := lockTurnSession(tx, sessionID); err != nil {
			return err
		}
		if err := s.checkTurn(tx, sessionID, turnID, claim); err != nil {
			return err
		}
		return stopInterruptedTurn(tx, user, reason)
	})
}

// Delivery can save the assistant row before the Agent finishes. Settle that
// row in place so its ID, files and transcript position survive the restart.
func stopInterruptedTurn(tx *gorm.DB, user conversationschema.ConversationMessage, reason string) error {
	updated := tx.Model(&conversationschema.ConversationMessage{}).
		Where("session_id = ? AND role = ? AND turn_id = ?", user.SessionID, models.ConversationMessageRoleAssistant, user.ID).
		Where("status = ? OR status IS NULL", models.ConversationMessageStatusUnset).
		Updates(map[string]any{"status": models.ConversationMessageStatusStopped, "error": reason})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected == 0 {
		var replies int64
		err := tx.Model(&conversationschema.ConversationMessage{}).
			Where("session_id = ? AND role = ? AND turn_id = ?", user.SessionID, models.ConversationMessageRoleAssistant, user.ID).
			Count(&replies).Error
		if err != nil || replies > 0 {
			return err
		}
		reply := conversationschema.ConversationMessage{
			ID: "reply:" + user.ID, SessionID: user.SessionID, TurnID: user.ID, ContextID: user.ContextID,
			Role: models.ConversationMessageRoleAssistant, Status: models.ConversationMessageStatusStopped, Error: reason,
		}
		if err := tx.Create(&reply).Error; err != nil {
			return err
		}
	}
	return tx.Model(&conversationschema.ConversationMessage{}).
		Where("id = ? AND session_id = ?", user.ID, user.SessionID).
		Update("status", models.ConversationMessageStatusStopped).Error
}
