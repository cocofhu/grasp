package store

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// Never load transcript bodies, attachments or waiting drafts just to decide
// whether the current context contains anything to summarize.
func (s *Records) HasContextHistory(ctx context.Context, sessionID, contextID string) (bool, error) {
	var ids []string
	err := publishedMessages(s.db.For(ctx).WithContext(ctx)).Model(&conversationschema.ConversationMessage{}).
		Where("session_id = ? AND context_id = ? AND role = ?", sessionID, contextID, messageapi.ConversationMessageRoleUser).
		Limit(1).Pluck("id", &ids).Error
	return len(ids) > 0, err
}

func compactEvents(id string, result conversationturn.Compaction, revision int, receipt []json.RawMessage) []json.RawMessage {
	result.Type, result.OpID, result.Revision = conversationturn.CompactionEvent, id, revision
	raw, _ := json.Marshal(result)
	return append([]json.RawMessage{raw}, receipt...)
}

func compactEvent(row conversationschema.ConversationMessage) conversationturn.Compaction {
	var event conversationturn.Compaction
	if row.Status != messageapi.ConversationMessageStatusContextCompact || len(row.Events) == 0 || json.Unmarshal(row.Events[0], &event) != nil || event.Type != conversationturn.CompactionEvent || event.OpID != row.ID {
		return conversationturn.Compaction{}
	}
	return event
}

func compactTurnState(row conversationschema.ConversationMessage) api.TurnState {
	switch compactEvent(row).State {
	case conversationturn.CompactRunning:
		return api.TurnRecorded
	case conversationturn.CompactCancelled:
		return api.TurnStopped
	case conversationturn.CompactFailed, conversationturn.CompactUnknown, conversationturn.CompactUnsupported:
		return api.TurnFailed
	case conversationturn.CompactCompleted, conversationturn.CompactPending, conversationturn.CompactSkipped, conversationturn.CompactApplied, conversationturn.CompactSuperseded:
		return api.TurnSucceeded
	}
	return api.TurnSucceeded // Legacy excerpt markers had no event.
}

func compactMarkers(tx *gorm.DB, sessionID string) *gorm.DB {
	return tx.Model(&conversationschema.ConversationMessage{}).Where("session_id = ? AND role = ? AND status = ?", sessionID, messageapi.ConversationMessageRoleSystem, messageapi.ConversationMessageStatusContextCompact)
}

// The conversation lock serializes reset ownership and marker changes. A
// skipped command must not hide the pending excerpt for a restored chat.
func finishExcerpt(tx *gorm.DB, sessionID, contextID string, state conversationturn.CompactionState) error {
	var row conversationschema.ConversationMessage
	err := compactMarkers(tx, sessionID).Select("id", "status", "events").Where("context_id = ?", contextID).Order("sequence desc").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	event := compactEvent(row)
	if event.State != conversationturn.CompactPending {
		return nil
	}
	event.State = state
	row.Events = compactEvents(row.ID, event, event.Revision+1, row.Events[1:])
	return compactMarkers(tx, sessionID).Where("id = ?", row.ID).Select("Events").Updates(&row).Error
}

// Acknowledgement is possible only after this transaction commits. Keep the
// original terminal position even if a later turn applies the excerpt.
func settleCompaction(tx *gorm.DB, sessionID, id string, out conversationturn.TurnResult, duration int64) error {
	var marker conversationschema.ConversationMessage
	if err := compactMarkers(tx, sessionID).Select("id", "context_id", "status", "events").Where("id = ?", id).Take(&marker).Error; err != nil {
		return err
	}
	old := compactEvent(marker)
	if old.State != conversationturn.CompactRunning {
		return nil
	}
	result := *out.Compaction
	if !result.NativeOutcome() || marker.ContextID != out.ContextID {
		return gorm.ErrInvalidData
	}
	if result.State == conversationturn.CompactUnsupported {
		updated := tx.Model(&conversationschema.Conversation{}).Where("id = ? AND context_id = ? AND context_reset_pending = ?", sessionID, marker.ContextID, "").
			Updates(map[string]any{"context_reset_pending": messageapi.ContextCommandCompact, "context_reset_turn_id": ""})
		if updated.Error != nil {
			return updated.Error
		}
		result = conversationturn.Compaction{Mode: conversationturn.CompactExcerpt, State: conversationturn.CompactPending}
		if updated.RowsAffected == 0 {
			result.State = conversationturn.CompactSuperseded
		}
	}
	marker.Events = compactEvents(id, result, old.Revision+1, out.Events)
	marker.Usage, marker.UsageByModel, marker.DurationMs, marker.Execution = out.Usage, out.ByModel, duration, out.Execution
	if err := compactMarkers(tx, sessionID).Where("id = ?", id).Select("Events", "Usage", "UsageByModel", "DurationMs", "Execution").Updates(&marker).Error; err != nil {
		return err
	}
	return advanceHistory(tx, sessionID)
}

func abandonCompaction(tx *gorm.DB, sessionID, id string, state conversationturn.CompactionState) error {
	var marker conversationschema.ConversationMessage
	if err := compactMarkers(tx, sessionID).Select("id", "context_id", "status", "events").Where("id = ?", id).Take(&marker).Error; err != nil {
		return err
	}
	if compactEvent(marker).State != conversationturn.CompactRunning {
		return nil
	}
	return settleCompaction(tx, sessionID, id, conversationturn.TurnResult{ContextID: marker.ContextID, Compaction: &conversationturn.Compaction{Mode: conversationturn.CompactNative, State: state}}, 0)
}

// A closed chat can discard its queue while the original worker is offline.
// Do not leave an unobservable operation running in the reopened transcript.
func discardCompactions(tx *gorm.DB, sessionID string, ids []string) error {
	var markers []conversationschema.ConversationMessage
	if err := compactMarkers(tx, sessionID).Select("id", "context_id", "status", "events").Where("id IN ?", ids).Find(&markers).Error; err != nil {
		return err
	}
	for _, row := range markers {
		if compactEvent(row).State != conversationturn.CompactRunning {
			continue
		}
		result := conversationturn.TurnResult{ContextID: row.ContextID, Compaction: &conversationturn.Compaction{Mode: conversationturn.CompactNative, State: conversationturn.CompactUnknown}}
		if err := settleCompaction(tx, sessionID, row.ID, result, 0); err != nil {
			return err
		}
	}
	return nil
}
