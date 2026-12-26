package preview

import (
	"context"
	"io"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

func (s *Service) binding(ctx context.Context, sessionID, user string) (sandboxapi.PreviewBinding, conversationapi.ChatBinding, bool) {
	if s.opts.Allocation == nil {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	chat, sb := s.opts.Allocation(ctx, sessionID, user)
	if sb == nil {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	return sandboxapi.PreviewBinding{
		ID: sb.ID, Name: sb.Name, Profile: chat.AgentName, SessionID: sessionID, Token: sb.Token, WorkDir: chat.WorkDir,
		Running: sb.Status == sandboxstate.SandboxStatusRunning,
	}, chat, true
}

// ActiveWorkspace exposes file access and preview persistence for the same
// authorized conversation. It never wakes or selects a different sandbox.
func (s *Service) ActiveWorkspace(ctx context.Context, sessionID string) (attachments.Workspace, bool) {
	if s == nil || s.opts.PinPreview == nil {
		return attachments.Workspace{}, false
	}
	row, chat, ok := s.binding(ctx, sessionID, "")
	if !ok || !row.Running {
		return attachments.Workspace{}, false
	}
	w := attachments.Workspace{
		SessionID: row.SessionID, WorkDir: row.WorkDir,
		Pin: func(ctx context.Context, name string) error { return s.opts.PinPreview(ctx, chat, name) },
	}
	if s.mgr != nil {
		w.Reader = func(ctx context.Context) (func(context.Context, string) (io.ReadCloser, error), error) {
			return s.mgr.ArtifactReader(ctx, row.Name)
		}
	}
	return w, true
}
