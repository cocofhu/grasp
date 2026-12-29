package session

import (
	"context"

	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	pricingconfig "github.com/cocofhu/grasp/plugins/identity/installation/api/pricing"
	"github.com/cocofhu/grasp/plugins/usage/api/queries"
	"github.com/cocofhu/grasp/plugins/usage/api/stats"
)

// TaskInfo includes a project aggregate only for authorized shared chats.
func (s *Service) TaskInfo(ctx context.Context, id, user string) (stats.ConversationTaskInfo, error) {
	session, err := s.Require(id, user)
	if err != nil {
		return stats.ConversationTaskInfo{}, err
	}
	ledger, settings := queries.ReaderFor(s.db), pricingconfig.New(s.db.WithContext(ctx))
	info, err := stats.ReadConversationTask(ctx, ledger, settings, session.ID)
	if err != nil || !messageapi.IsProjectChat(session.ID) {
		return info, err
	}
	aggregate, err := ledger.ProjectUsage(ctx, s.SharedSessionIDs(ctx, session.UserID, session.ProjectID))
	if err != nil {
		return stats.ConversationTaskInfo{}, err
	}
	usage := stats.SummarizeUsage(aggregate, settings)
	info.ProjectUsage = &usage
	return info, nil
}
