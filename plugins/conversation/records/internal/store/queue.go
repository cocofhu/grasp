package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/kernel/i18n"
	conversationmsg "github.com/cocofhu/grasp/plugins/conversation/messages"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// StopDiscardedInputs settles pre-recorded handoffs and turns abandoned when
// a session ended. The caller holds the FIFO lock in this transaction.
func (s *Records) StopDiscardedInputs(ctx context.Context, sessionID string, ids []string) error {
	db := s.db.For(ctx).WithContext(ctx)
	// A withdrawn draft has no independent transcript entry. Keep its
	// receipt so a delayed retry cannot enqueue it again.
	if err := s.DeleteQueuedUsers(ctx, sessionID, ids); err != nil {
		return err
	}
	if err := discardCompactions(db, sessionID, ids); err != nil {
		return err
	}
	if err := releaseDiscarded(db, sessionID, ids); err != nil {
		return err
	}
	completed := db.Model(&conversationschema.ConversationMessage{}).Select("turn_id").
		Where("session_id = ? AND role = ? AND turn_id IN ? AND status <> ?", sessionID, messageapi.ConversationMessageRoleAssistant, ids, messageapi.ConversationMessageStatusUnset)
	var unfinished []string
	err := db.Model(&conversationschema.ConversationMessage{}).
		Where("session_id = ? AND role = ? AND id IN ?", sessionID, messageapi.ConversationMessageRoleUser, ids).
		Where("status IS NULL OR status = ?", messageapi.ConversationMessageStatusUnset).
		Where("id NOT IN (?)", completed).Pluck("id", &unfinished).Error
	if err != nil || len(unfinished) == 0 {
		return err
	}
	if err := advanceHistory(db, sessionID); err != nil {
		return err
	}
	return db.Model(&conversationschema.ConversationMessage{}).Where("session_id = ?", sessionID).
		Where("(role = ? AND id IN ?) OR (role = ? AND turn_id IN ?)", messageapi.ConversationMessageRoleUser, unfinished, messageapi.ConversationMessageRoleAssistant, unfinished).
		Where("status IS NULL OR status = ?", messageapi.ConversationMessageStatusUnset).
		Update("status", messageapi.ConversationMessageStatusStopped).Error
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
	err := db.Select("created_at").Where("session_id = ? AND id = ? AND role = ?", sessionID, turnID, messageapi.ConversationMessageRoleUser).
		Where("status IS NULL OR status = ?", messageapi.ConversationMessageStatusUnset).
		Where("NOT EXISTS (?)", db.Model(&conversationschema.ConversationMessage{}).Select("1").
			Where("session_id = ? AND turn_id = ? AND role = ? AND status <> ?", sessionID, turnID, messageapi.ConversationMessageRoleAssistant, messageapi.ConversationMessageStatusUnset)).
		Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Keep the ordinary recovery path independent of event payloads.
		var marker conversationschema.ConversationMessage
		err = compactMarkers(db, sessionID).Select("id", "created_at", "status", "events").Where("id = ?", turnID).Take(&marker).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return time.Time{}, nil
		}
		if err != nil || compactEvent(marker).State != conversationturn.CompactRunning {
			return time.Time{}, err
		}
		return marker.CreatedAt, nil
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
		if err := s.checkTerminal(tx, sessionID, turnID, claim); err != nil {
			return err
		}
		started, err := unfinishedTurnStart(tx, sessionID, turnID)
		if err != nil || started.IsZero() {
			return err
		}
		stopped := tx.Model(&conversationschema.ConversationMessage{}).
			Where("session_id = ? AND id = ? AND role = ?", sessionID, turnID, messageapi.ConversationMessageRoleUser).
			Where("status IS NULL OR status = ?", messageapi.ConversationMessageStatusUnset).
			Update("status", messageapi.ConversationMessageStatusStopped)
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
	return s.finishClaimedTurn(sessionID, turnID, claim, messageapi.ConversationMessageStatusFailed, i18n.Text(i18n.EN, conversationmsg.StatusTurnFailed, nil))
}

// StopClaimedTurn settles revoked work without running it or pinning references.
func (s *Records) StopClaimedTurn(sessionID, turnID, claim string) error {
	return s.finishClaimedTurn(sessionID, turnID, claim, messageapi.ConversationMessageStatusStopped, "")
}

func (s *Records) finishClaimedTurn(sessionID, turnID, claim string, status messageapi.ConversationMessageStatus, reason string) error {
	return s.connection().Transaction(func(tx *gorm.DB) error {
		var session conversationschema.Conversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "context_id").
			Take(&session, "id = ?", sessionID).Error; err != nil {
			return err
		}
		if err := s.checkTerminal(tx, sessionID, turnID, claim); err != nil {
			return err
		}
		if err := advanceHistory(tx, sessionID); err != nil {
			return err
		}
		var input conversationschema.ConversationMessage
		err := tx.Select("id", "status").Where("id = ? AND session_id = ?", turnID, sessionID).Take(&input).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Even a rejected user payload needs a visible outcome for its receipt.
			return tx.Create(&conversationschema.ConversationMessage{
				ID: turnID, SessionID: sessionID, ContextID: session.ContextID, Role: messageapi.ConversationMessageRoleSystem,
				Content: reason, Status: status, Error: reason,
			}).Error
		}
		if err != nil {
			return err
		}
		if input.Status == messageapi.ConversationMessageStatusContextCompact {
			state := conversationturn.CompactUnknown
			if status == messageapi.ConversationMessageStatusStopped {
				state = conversationturn.CompactCancelled
			}
			return abandonCompaction(tx, sessionID, turnID, state)
		}
		if input.Status == messageapi.ConversationMessageStatusQueued {
			return publishQueuedUser(tx, &conversationschema.ConversationMessage{
				ID: turnID, SessionID: sessionID, ContextID: session.ContextID, Role: messageapi.ConversationMessageRoleUser,
				Status: status, Error: reason,
			})
		}
		started, err := unfinishedTurnStart(tx, sessionID, turnID)
		if err != nil || started.IsZero() {
			return err
		}
		return tx.Model(&conversationschema.ConversationMessage{}).Where("session_id = ?", sessionID).
			Where("id = ? OR (role = ? AND turn_id = ?)", turnID, messageapi.ConversationMessageRoleAssistant, turnID).
			Updates(map[string]any{"status": status, "error": reason}).Error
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
	if user.Status == messageapi.ConversationMessageStatusQueued {
		// An uncommitted context command can still apply under the next claim.
		return false, nil
	}
	running := compactEvent(user).State == conversationturn.CompactRunning
	if !running && (user.Role == messageapi.ConversationMessageRoleSystem || user.Status != messageapi.ConversationMessageStatusUnset) {
		return true, nil
	}
	reason := i18n.Text(i18n.EN, conversationmsg.StatusRestartStopped, nil)
	return true, db.Transaction(func(tx *gorm.DB) error {
		if err := lockTurnSession(tx, sessionID); err != nil {
			return err
		}
		if err := s.checkTerminal(tx, sessionID, turnID, claim); err != nil {
			return err
		}
		if running {
			return abandonCompaction(tx, sessionID, turnID, conversationturn.CompactUnknown)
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
		Where("session_id = ? AND role = ? AND turn_id = ?", user.SessionID, messageapi.ConversationMessageRoleAssistant, user.ID).
		Where("status = ? OR status IS NULL", messageapi.ConversationMessageStatusUnset).
		Updates(map[string]any{"status": messageapi.ConversationMessageStatusStopped, "error": reason})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected == 0 {
		var replies int64
		err := tx.Model(&conversationschema.ConversationMessage{}).
			Where("session_id = ? AND role = ? AND turn_id = ?", user.SessionID, messageapi.ConversationMessageRoleAssistant, user.ID).
			Count(&replies).Error
		if err != nil || replies > 0 {
			return err
		}
		reply := conversationschema.ConversationMessage{
			ID: "reply:" + user.ID, SessionID: user.SessionID, TurnID: user.ID, ContextID: user.ContextID,
			Role: messageapi.ConversationMessageRoleAssistant, Status: messageapi.ConversationMessageStatusStopped, Error: reason,
		}
		if err := tx.Create(&reply).Error; err != nil {
			return err
		}
	}
	return tx.Model(&conversationschema.ConversationMessage{}).
		Where("id = ? AND session_id = ?", user.ID, user.SessionID).
		Update("status", messageapi.ConversationMessageStatusStopped).Error
}
