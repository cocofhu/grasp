package session

import (
	"context"

	"github.com/cocofhu/grasp/internal/reporting"
)

// TaskInfo summarizes the entire owned Conversation, including previous sandboxes.
func (s *ConversationService) TaskInfo(ctx context.Context, id, user string) (reporting.ConversationTaskInfo, error) {
	session, err := s.Require(id, user)
	if err != nil {
		return reporting.ConversationTaskInfo{}, err
	}
	return reporting.ReadConversationTask(ctx, s.db, session.ID, session.UserID)
}
