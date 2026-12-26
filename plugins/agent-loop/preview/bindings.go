package preview

import (
	"context"
	"io"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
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

// ActiveWorkspace exposes file access for the authorized conversation. It never wakes or selects a different sandbox.
func (s *Service) ActiveWorkspace(ctx context.Context, sessionID string) (attachments.Workspace, bool) {
	row, ok := s.binding(ctx, sessionID, "")
	if !ok || !row.Running {
		return attachments.Workspace{}, false
	}
	w := attachments.Workspace{
		SessionID: row.SessionID, WorkDir: row.WorkDir,
	}
	if s.mgr != nil {
		w.Reader = func(ctx context.Context) (func(context.Context, string) (io.ReadCloser, error), error) {
			return s.mgr.ArtifactReader(ctx, row.Name)
		}
	}
	return w, true
}
