package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/database"
)

// Serialize transcript writes with permanent deletion, including workers
// still winding down in a previous controller process.
func lockTurnSession(tx *gorm.DB, id string) error {
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
		Take(&conversationschema.Conversation{}, "id = ?", id).Error
}

// The marker commits with the message, so a peer that observes it can read
// the new transcript even on databases with coarse timestamp precision.
func advanceHistory(tx *gorm.DB, id string) error {
	return tx.Model(&conversationschema.Conversation{}).Where("id = ?", id).
		UpdateColumn("history_revision", gorm.Expr("history_revision + 1")).Error
}

// WithTurnGuard lets the queue owner validate the active turn inside
// transcript transactions without exposing its tables to the Conversation store.
func (s *Records) WithTurnGuard(guard func(*gorm.DB, string, string, string) error) *Records {
	s.turnGuard = guard
	return s
}

// WithRetirement clears platform access in the transaction settling a turn.
func (s *Records) WithRetirement(retire func(*gorm.DB, string, string) error) *Records {
	s.retireTurn = retire
	return s
}

func (s *Records) checkTerminal(tx *gorm.DB, id, turn, claim string) error {
	if err := s.checkTurn(tx, id, turn, claim); err != nil {
		return err
	}
	if s.retireTurn != nil {
		return s.retireTurn(tx, id, turn)
	}
	return nil
}

func (s *Records) checkTurn(tx *gorm.DB, sessionID, turnID, claim string) error {
	if s.turnGuard == nil {
		return errors.New("turn owner unavailable")
	}
	return s.turnGuard(tx, sessionID, turnID, claim)
}

// RecordPreparationFailure leaves a reply even when the CLI never starts. The
// transcript renders failures on assistant rows, including after a reload.
func (s *Records) RecordPreparationFailure(ctx context.Context, sessionID, turnID, contextID string, started time.Time, err error, render func(i18n.Tag, error) string, claim string) error {
	status := messageapi.ConversationMessageStatusFailed
	if ctx.Err() != nil {
		status = messageapi.ConversationMessageStatusStopped
	}
	// A cancelled worker must still commit its terminal reply independently.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(database.WithTx(ctx, nil)), 10*time.Second)
	defer cancel()
	return s.db.For(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var session conversationschema.Conversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
			Take(&session, "id = ?", sessionID).Error; err != nil {
			return err
		}
		if err := s.checkTurn(tx, sessionID, turnID, claim); err != nil {
			return err
		}
		if e := advanceHistory(tx, sessionID); e != nil {
			return e
		}
		errText := render(i18n.EN, err)
		reply := conversationschema.ConversationMessage{
			ID: "reply:" + turnID, TurnID: turnID, SessionID: sessionID, ContextID: contextID, Role: messageapi.ConversationMessageRoleAssistant,
			Status: status, Error: errText, DurationMs: time.Since(started).Milliseconds(),
		}
		if err := tx.Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND id = ?", sessionID, turnID).
			Updates(map[string]any{"status": status, "error": errText}).Error; err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"status", "error", "duration_ms", "turn_id"})}).Create(&reply).Error
	})
}

// SaveUserMessage publishes the admitted input with its execution-time references.
func (s *Records) SaveUserMessage(sessionID string, input conversationturn.UserTurn, started time.Time,
	pin func(*api.Session, []chatref.Reference) []chatref.Reference,
) (conversationturn.SavedUser, error) {
	row, err := s.Load(sessionID)
	if err != nil {
		return conversationturn.SavedUser{}, err
	}
	var titleSourceID string
	userMsg := conversationschema.ConversationMessage{ID: input.ID, SessionID: sessionID, Sender: input.Sender, ContextID: row.ContextID, Role: messageapi.ConversationMessageRoleUser, Content: input.Text, Images: input.Images, Annotations: input.Annotations}
	if len(input.References) > 0 {
		userMsg.References = pin(row, input.References)
	}
	// A resumed operation observes the saved user turn without rebinding the
	// agent. Make ownership of its pending reset durable before dispatch.
	err = s.connection().Transaction(func(tx *gorm.DB) error {
		if err := lockTurnSession(tx, sessionID); err != nil {
			return err
		}
		if err := s.checkTurn(tx, sessionID, input.ID, input.Claim); err != nil {
			return err
		}
		var stored conversationschema.ConversationMessage
		err := tx.Select("id", "status").Where("session_id = ? AND id = ? AND role = ?", sessionID, input.ID, messageapi.ConversationMessageRoleUser).
			Take(&stored).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound) && !input.Admitted:
			if err := tx.Create(&userMsg).Error; err != nil {
				return err
			}
		case err != nil:
			return err
		case stored.Status == messageapi.ConversationMessageStatusQueued:
			if err := publishQueuedUser(tx, &userMsg); err != nil {
				return err
			}
		default:
			// A lost commit acknowledgement or a takeover must preserve
			// the original context, pinned references and transcript order.
			if err := tx.Where("session_id = ? AND id = ?", sessionID, input.ID).Take(&stored).Error; err != nil {
				return err
			}
			if stored.ContextID != row.ContextID || stored.Content != input.Text || stored.Status != messageapi.ConversationMessageStatusUnset {
				return gorm.ErrInvalidData
			}
			userMsg = stored
			return nil
		}
		if changed, err := applyFirstTitle(tx, sessionID, input.TitleText()); err != nil {
			return err
		} else if changed {
			titleSourceID = row.SourceSessionID
		}
		updates := map[string]any{"last_active_at": &started, "history_revision": gorm.Expr("history_revision + 1")}
		session := tx.Model(&conversationschema.Conversation{}).Where("id = ?", sessionID)
		if row.ContextResetPending != "" {
			updates["context_reset_turn_id"] = input.ID
			session = session.Where("context_id = ? AND context_reset_pending = ?", row.ContextID, row.ContextResetPending)
		}
		return session.Updates(updates).Error
	})
	return conversationturn.SavedUser{ID: userMsg.ID, ContextID: userMsg.ContextID, References: userMsg.References, TitleSourceID: titleSourceID}, err
}

// ClaimRestoredContext binds a reset created by the wake that followed
// SaveUserMessage. A newer explicit context command must remain untouched.
func (s *Records) ClaimRestoredContext(sessionID, contextID, turnID, claim string) error {
	return s.connection().Transaction(func(tx *gorm.DB) error {
		if err := lockTurnSession(tx, sessionID); err != nil {
			return err
		}
		if err := s.checkTurn(tx, sessionID, turnID, claim); err != nil {
			return err
		}
		return tx.Model(&conversationschema.Conversation{}).
			Where("id = ? AND context_id = ? AND context_reset_pending = ?", sessionID, contextID, messageapi.ContextRestore).
			UpdateColumn("context_reset_turn_id", turnID).Error
	})
}

// settleReply runs under the session and claim locks. The boolean reports
// a previously settled turn so retries also skip session and usage updates.
func settleReply(tx *gorm.DB, reply conversationschema.ConversationMessage, failed bool) (bool, error) {
	var tools conversationschema.ConversationMessage
	err := tx.Select("id", "turn_id", "context_id", "status", "questions", "forms", "files").
		Where("session_id = ? AND id = ?", reply.SessionID, reply.ID).Take(&tools).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	if tools.ID != "" {
		if tools.TurnID != reply.TurnID || tools.ContextID != reply.ContextID {
			return false, errors.New("reply belongs to another turn")
		}
		if tools.Status != messageapi.ConversationMessageStatusUnset {
			return true, nil
		}
		// A steer might already have pinned a later message. Publish the
		// completed reply at a new sequence, preserving the stable ID and
		// every tool write committed under the session lock.
		reply.Questions, reply.Forms, reply.Files = tools.Questions, tools.Forms, tools.Files
		if err := tx.Where("session_id = ? AND id = ?", reply.SessionID, reply.ID).Delete(&tools).Error; err != nil {
			return false, err
		}
	}
	if tools.ID != "" || reply.Content != "" || len(reply.Events) > 0 || failed || len(reply.Files) > 0 {
		insert := tx.Create(&reply)
		if insert.Error != nil {
			return false, insert.Error
		}
		if insert.RowsAffected != 1 {
			return false, errors.New("assistant reply was not inserted")
		}
	}
	return false, nil
}

// A successful turn consumes an excerpt only if it still owns the reset.
func finishContextReset(tx *gorm.DB, sessionID, contextID, turnID string) error {
	cleared := tx.Model(&conversationschema.Conversation{}).
		Where("id = ? AND context_id = ? AND context_reset_turn_id = ?", sessionID, contextID, turnID).
		Updates(map[string]any{"context_reset_pending": "", "context_reset_turn_id": ""})
	if cleared.Error != nil || cleared.RowsAffected != 1 {
		return cleared.Error
	}
	return finishExcerpt(tx, sessionID, contextID, conversationturn.CompactApplied)
}

// SaveTurnResult persists the reply with its delivered files, settles the
// user row and session flags, and ledgers the usage.
func (s *Records) SaveTurnResult(sessionID, turnID string, started time.Time, out conversationturn.TurnResult,
	readFiles func(context.Context, string, string) ([]attachments.ArtifactAttachment, error),
) error {
	reply := conversationschema.ConversationMessage{
		ID: "reply:" + turnID, TurnID: turnID, SessionID: sessionID, ContextID: out.ContextID, Role: messageapi.ConversationMessageRoleAssistant, Content: out.Text, Events: out.Events,
		Status: out.Status, Error: out.ErrorText, Usage: out.Usage, UsageByModel: out.ByModel,
		Execution:  out.Execution,
		DurationMs: time.Since(started).Milliseconds(),
	}
	db := s.connection()
	if out.Compaction == nil {
		deliveries, deliveryErr := readFiles(db.Statement.Context, sessionID, turnID)
		if deliveryErr != nil {
			log.Warn().Err(deliveryErr).Msg("read delivered files")
		}
		reply.Files = append(reply.Files, deliveries...)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var session conversationschema.Conversation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "title", "chat_id", "chat_version", "workspace_deleted").
			Take(&session, "id = ?", sessionID).Error; err != nil {
			return err
		}
		if err := s.checkTerminal(tx, sessionID, turnID, out.Claim); err != nil {
			return err
		}
		if out.Compaction != nil {
			return settleCompaction(tx, sessionID, turnID, out, reply.DurationMs)
		}
		if settled, err := settleReply(tx, reply, out.Failed); err != nil || settled {
			return err
		}
		if err := applyNativeTitle(tx, &session, out); err != nil {
			return err
		}
		if out.Status != messageapi.ConversationMessageStatusOK {
			if err := tx.Model(&conversationschema.ConversationMessage{}).Where("id = ?", turnID).Update("status", out.Status).Error; err != nil {
				return err
			}
		}
		if out.ResetContext && out.Status == messageapi.ConversationMessageStatusOK {
			if err := finishContextReset(tx, sessionID, out.ContextID, turnID); err != nil {
				return err
			}
		}
		now := time.Now()
		return tx.Model(&conversationschema.Conversation{}).Where("id = ?", sessionID).
			Updates(map[string]any{"last_active_at": &now, "history_revision": gorm.Expr("history_revision + 1")}).Error
	})
}

// FinalReply reads the immutable receipt committed by SaveTurnResult. Neither
// the user admission nor an assistant placeholder is evidence of delivery.
// Always read outside the caller's transaction, including on a lost commit.
func (s *Records) FinalReply(ctx context.Context, sessionID, turnID string) (string, []json.RawMessage, error) {
	ctx = database.WithTx(ctx, nil)
	var reply conversationschema.ConversationMessage
	err := s.db.For(ctx).WithContext(ctx).Select("id", "events", "status").
		Where("session_id = ? AND turn_id = ?", sessionID, turnID).
		Where("(id = ? AND role = ? AND status IN ?) OR (id = ? AND role = ? AND status = ?)",
			"reply:"+turnID, messageapi.ConversationMessageRoleAssistant, []messageapi.ConversationMessageStatus{
				messageapi.ConversationMessageStatusOK, messageapi.ConversationMessageStatusStopped, messageapi.ConversationMessageStatusFailed,
			}, turnID, messageapi.ConversationMessageRoleSystem, messageapi.ConversationMessageStatusContextCompact).Take(&reply).Error
	if err == nil && reply.ID == turnID {
		if len(reply.Events) < 2 || compactEvent(reply).State == conversationturn.CompactRunning {
			return "", nil, nil
		}
		return "reply:" + turnID, reply.Events[1:], nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil, nil
	}
	return reply.ID, reply.Events, err
}
