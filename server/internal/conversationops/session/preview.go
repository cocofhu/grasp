package session

import (
	"github.com/cocofhu/grasp/internal/models"
)

// PreviewTranscript combines saved messages with the current turn for the
// explicit main-conversation share. Callers must sanitize its event timeline.
func (s *Service) PreviewTranscript(id, user string) ([]ConversationPreviewMessage, bool, error) {
	messages, err := s.previewMessages(id, user)
	if err != nil {
		return messages, false, err
	}
	live, busy := s.PreviewLiveReply(id)
	if live == nil {
		return messages, busy, nil
	}
	for i, message := range messages {
		if "live:"+message.ID != live.ID {
			continue
		}
		// The finished reply may already be saved while the queue is settling.
		for _, next := range messages[i+1:] {
			if next.Role == models.ConversationMessageRoleAssistant {
				return messages, busy, nil
			}
		}
		// Later system messages must not hide the active reply.
		messages = append(messages, ConversationPreviewMessage{})
		copy(messages[i+2:], messages[i+1:])
		messages[i+1] = *live
		break
	}
	return messages, busy, nil
}

// PreviewLiveReply returns the original view of the active public reply.
func (s *Service) PreviewLiveReply(id string) (*ConversationPreviewMessage, bool) {
	reply, busy := s.previewLiveReply(id)
	if reply == nil {
		return nil, busy
	}
	return &ConversationPreviewMessage{ID: reply.id, Role: models.ConversationMessageRoleAssistant, Content: reply.text, Events: reply.events, Execution: reply.execution}, busy
}

// PreviewPending returns the original view of turns waiting in the public chat.
func (s *Service) PreviewPending(id string) []ConversationPreviewMessage {
	pending := s.previewPending(id)
	if pending == nil {
		return nil
	}
	out := make([]ConversationPreviewMessage, 0, len(pending))
	for _, item := range pending {
		out = append(out, ConversationPreviewMessage{ID: item.ID, Role: models.ConversationMessageRoleUser, Content: item.Text,
			Images: item.Images, Annotations: item.Annotations})
	}
	return out
}
