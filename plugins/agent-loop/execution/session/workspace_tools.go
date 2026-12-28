package session

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
)

// Recheck the persisted session and grants at the point of use.
func (s *Service) toolSource(ctx context.Context, id, token string, required ...grantsapi.WorkspaceToolKind) (*conversationapi.Session, error) {
	denied := apperr.New(http.StatusForbidden, apperr.AccessDenied, "workspace tool permission denied", nil)
	source, err := s.LoadContext(ctx, id)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || token == "" || s.requireTool == nil {
		return nil, denied
	}
	if source.WorkspaceDeleted || source.Status != sessionstate.Running {
		return nil, conversationops.SessionClosed()
	}
	a, ok := s.agents.Get(source.AgentName)
	for _, grant := range required {
		if !ok || !a.Capabilities.HasTool(string(grant)) || s.requireTool(ctx, id, token, string(grant)) != nil {
			return nil, denied
		}
	}
	return source, nil
}

// Preview subscribers must not learn any conversation details.
func (s *Service) workspaceChanged(id string) {
	if chat := s.lookup(id); chat != nil {
		chat.publish(string(ConversationEventWorkspaceChanged), map[string]any{})
	}
}
