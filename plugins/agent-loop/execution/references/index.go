package references

import (
	"context"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"
	agentloopmsg "github.com/cocofhu/grasp/plugins/agent-loop/messages"
	"github.com/cocofhu/grasp/plugins/code-hosting/api/gitref"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
)

func newConversationReferenceScope(sessionID, userID, agent string, repos []gitref.SessionRepo) chatref.ReferenceScope {
	return chatref.ReferenceScope{SessionID: sessionID, UserID: userID, AgentName: agent, Repos: repos}
}

// RenderIndex lists references from earlier turns for an Agent that starts over.
func (s *Service) RenderIndex(l lang.Tag, references []chatref.Reference) string {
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
	return prompts.Text(l, agentloopmsg.ReferenceIndexHeader, nil) + strings.Join(lines, "\n") + "\n\n"
}
