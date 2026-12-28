package session

import (
	"context"
	"net/http"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationops "github.com/cocofhu/grasp/plugins/agent-loop/execution"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/handoff"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

// Recheck the persisted session and grants at the point of use, including
// when an isolated handoff returns from a slow checkout.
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
		// Isolated handoff needs the additional grant even though the Runner
		// does not expose workspace_create as a standalone operation.
		require := s.requireTool
		if _, bound := turnqueue.HandoffOrigin(ctx); bound && grant == grantsapi.WorkspaceToolCreate && required[0] == grantsapi.WorkspaceToolHandoff && s.platform != nil {
			require = s.platform.Authorize
		}
		if !ok || !a.Capabilities.HasTool(string(grant)) || require(ctx, id, token, string(grant)) != nil {
			return nil, denied
		}
	}
	return source, nil
}

// CreateWorkspace derives the checkout scope from the authenticated session.
func (s *Service) CreateWorkspace(ctx context.Context, id, token string, in projectapi.SpaceInput) (projectapi.Space, error) {
	source, err := s.toolSource(ctx, id, token, grantsapi.WorkspaceToolCreate)
	if err != nil {
		return projectapi.Space{}, err
	}
	in.SourceSpaceID = source.SpaceID
	space, err := s.projects.CreateSpace(ctx, source.UserID, source.ProjectID, in)
	if err == nil {
		s.workspaceChanged(source.ID)
	}
	return space, err
}

func (s *Service) AgentHandoff(ctx context.Context, call toolapi.Invocation) (string, bool) {
	if call.Restricted {
		return "workspace tool permission denied", true
	}
	result, err := s.handoff().Execute(ctx, call.SessionID, call.Token, call.Arguments)
	if err != nil {
		return err.Error(), true
	}
	return result, false
}

func (s *Service) handoff() handoff.Executor {
	return handoff.Executor{
		Records: s, Source: s.toolSource, Projects: s.projects,
		Existing: s.existingSession, Reserve: s.reserveSession,
		Append: s.appendHandoff, Share: s.shareHandoff,
		Notify: s.workspaceChanged, ValidateTarget: s.validateHandoffTarget,
	}
}

// Preview subscribers must not learn any conversation details.
func (s *Service) workspaceChanged(id string) {
	if chat := s.lookup(id); chat != nil {
		chat.publish(string(ConversationEventWorkspaceChanged), map[string]any{})
	}
}
