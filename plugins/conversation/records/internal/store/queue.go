package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// StopDiscardedInputs settles pre-recorded handoffs and turns abandoned when
// a session ended. The caller holds the FIFO lock in this transaction.
func (s *Records) StopDiscardedInputs(ctx context.Context, sessionID string, ids []string) error {
	db := s.db.For(ctx).WithContext(ctx)
	if err := releaseDiscarded(db, sessionID, ids); err != nil {
		return err
	}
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
	if err := advanceHistory(db, sessionID); err != nil {
		return err
	}
	return db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ?", sessionID).
		Where("(role = ? AND id IN ?) OR (role = ? AND turn_id IN ?)", models.ConversationMessageRoleUser, unfinished, models.ConversationMessageRoleAssistant, unfinished).
		Where("status IS NULL OR status = ?", models.ConversationMessageStatusUnset).
		Update("status", models.ConversationMessageStatusStopped).Error
}

func (s *Records) SessionsUsingSandbox(sandboxID uint) ([]string, error) {
	var ids []string
	err := s.connection().Model(&conversationschema.Conversation{}).Where("sandbox_id = ?", sandboxID).Pluck("id", &ids).Error
	return ids, err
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
		return advanceHistory(tx, sessionID)
	})
}

// FailTurnStorage records a terminal failure without requiring the rejected
// assistant insert. A previously committed answer wins over a lost acknowledgement.
func (s *Records) FailTurnStorage(sessionID, turnID, claim string) error {
	return s.connection().Transaction(func(tx *gorm.DB) error {
		var session conversationschema.Conversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "context_id").
			Take(&session, "id = ?", sessionID).Error; err != nil {
			return err
		}
		if err := s.checkTurn(tx, sessionID, turnID, claim); err != nil {
			return err
		}
		reason := prompts.Text(lang.EN, prompts.StatusTurnFailed, nil)
		if err := advanceHistory(tx, sessionID); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&conversationschema.ConversationMessage{}).Where("id = ? AND session_id = ?", turnID, sessionID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			// Even a rejected user payload needs a visible outcome for its receipt.
			return tx.Create(&conversationschema.ConversationMessage{
				ID: turnID, SessionID: sessionID, ContextID: session.ContextID, Role: models.ConversationMessageRoleSystem,
				Content: reason, Status: models.ConversationMessageStatusFailed, Error: reason,
			}).Error
		}
		started, err := unfinishedTurnStart(tx, sessionID, turnID)
		if err != nil || started.IsZero() {
			return err
		}
		return tx.Model(&conversationschema.ConversationMessage{}).Where("session_id = ?", sessionID).
			Where("id = ? OR (role = ? AND turn_id = ?)", turnID, models.ConversationMessageRoleAssistant, turnID).
			Updates(map[string]any{"status": models.ConversationMessageStatusFailed, "error": reason}).Error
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
	reason := prompts.Text(lang.EN, prompts.StatusRestartStopped, nil)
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
	if err := advanceHistory(tx, user.SessionID); err != nil {
		return err
	}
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
