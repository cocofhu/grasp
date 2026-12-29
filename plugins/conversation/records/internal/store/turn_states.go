package store

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
)

// SavedTurnStates reads only identity and status, independent of the loaded
// transcript page. An attachment placeholder is not a completed reply.
func (s *Records) SavedTurnStates(ctx context.Context, sessionID string, ids []string) (map[string]api.TurnState, error) {
	var rows []conversationschema.ConversationMessage
	err := publishedMessages(s.db.For(ctx).WithContext(ctx)).Select("id, role, turn_id, status, CASE WHEN status = ? THEN events END AS events", messageapi.ConversationMessageStatusContextCompact).
		Where("session_id = ? AND ((role <> ? AND id IN ?) OR (role = ? AND turn_id IN ?))",
			sessionID, messageapi.ConversationMessageRoleAssistant, ids, messageapi.ConversationMessageRoleAssistant, ids).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	states := make(map[string]api.TurnState, len(ids))
	for _, id := range ids {
		states[id] = api.TurnAbsent
	}
	for _, row := range rows {
		id := row.ID
		if row.Role == messageapi.ConversationMessageRoleAssistant {
			id = row.TurnID
		}
		switch row.Status {
		case messageapi.ConversationMessageStatusOK, messageapi.ConversationMessageStatusContextNew:
			states[id] = api.TurnSucceeded
		case messageapi.ConversationMessageStatusContextCompact:
			states[id] = compactTurnState(row)
		case messageapi.ConversationMessageStatusFailed:
			states[id] = api.TurnFailed
		case messageapi.ConversationMessageStatusStopped:
			states[id] = api.TurnStopped
		default:
			if states[id] == api.TurnAbsent {
				states[id] = api.TurnRecorded
			}
		}
	}
	return states, nil
}
