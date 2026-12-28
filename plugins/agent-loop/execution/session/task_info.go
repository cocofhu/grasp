package session

import (
	"context"

	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
)

// TaskInfo summarizes the entire owned Conversation, including previous sandboxes.
func (s *Service) TaskInfo(ctx context.Context, id, user string) (stats.ConversationTaskInfo, error) {
	session, err := s.Require(id, user)
	if err != nil {
		return stats.ConversationTaskInfo{}, err
	}
	return stats.ReadConversationTask(ctx, queries.ReaderFor(s.db), pricingconfig.New(s.db.WithContext(ctx)), session.ID)
}
