package references

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

func newConversationReferenceScope(sessionID, userID, agent string, repos []gitref.SessionRepo) chatref.ReferenceScope {
	return chatref.ReferenceScope{SessionID: sessionID, UserID: userID, AgentName: agent, Repos: repos}
}

// RenderIndex lists references from earlier turns for an Agent that starts over.
func (s *Service) RenderIndex(l i18n.Tag, references []chatref.Reference) string {
	var lines []string
	sources := s.sources
	ctx := context.Background()
	for _, ref := range references {
		display := sources.Describe(ctx, chatref.ReferenceDisplayRequest{Language: l, Reference: ref, Index: true})
		lines = append(lines, display.Text)
	}
	if len(lines) == 0 {
		return ""
	}
	return i18n.Text(l, agentloopmsg.ReferenceIndexHeader, nil) + strings.Join(lines, "\n") + "\n\n"
}
