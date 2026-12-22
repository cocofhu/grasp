package session

import (
	"context"

	"github.com/cocofhu/grasp/plugins/conversation/reporting"
)

// TaskInfo summarizes the entire owned Conversation, including previous sandboxes.
func (s *Service) TaskInfo(ctx context.Context, id, user string) (reporting.ConversationTaskInfo, error) {
	session, err := s.Require(id, user)
	if err != nil {
		return reporting.ConversationTaskInfo{}, err
	}
	return reporting.ReadConversationTask(ctx, s.db, session.ID, session.UserID)
}
