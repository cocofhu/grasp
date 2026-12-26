package preview

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func (s *Service) binding(ctx context.Context, sessionID, user string) (sandboxapi.PreviewBinding, bool) {
	if s == nil || s.opts.Allocation == nil {
		return sandboxapi.PreviewBinding{}, false
	}
	chat, sb := s.opts.Allocation(ctx, sessionID, user)
	if sb == nil {
		return sandboxapi.PreviewBinding{}, false
	}
	return sandboxapi.PreviewBinding{
		ID: sb.ID, Name: sb.Name, Profile: chat.AgentName, SessionID: sessionID, Token: sb.Token, WorkDir: chat.WorkDir,
		Running: sb.Status == sandboxstate.SandboxStatusRunning,
	}, true
}
