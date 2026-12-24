package preview

import (
	"context"
	"io"
	"strings"

	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxstorage "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

type previewRecords struct {
	checkMembership func(context.Context, string) error
	sessions        conversationapi.PreviewSessions
	residents       sandboxstorage.ResidentLookup
}

func (s *previewRecords) binding(ctx context.Context, sessionID, user string) (sandboxapi.PreviewBinding, conversationapi.ChatBinding, bool) {
	if s.sessions == nil || s.residents == nil || sessionID == "" {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	chat, err := s.sessions.ChatBinding(ctx, sessionID)
	if err != nil || !chat.Running || chat.ProjectID == "" ||
		chat.UserID == "" || user != "" && chat.UserID != user || chat.SandboxID == 0 {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	if s.checkMembership != nil && s.checkMembership(ctx, chat.UserID) != nil {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	sb, err := s.residents.Get(chat.SandboxID)
	if err != nil || sb == nil || sb.CleanupPending || !sb.OwnedBy(chat.UserID) || sb.ProjectID != chat.ProjectID ||
		strings.TrimSpace(sb.Name) == "" {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	return sandboxapi.PreviewBinding{
		ID: sb.ID, Name: sb.Name, Profile: chat.AgentName, SessionID: sessionID, Token: sb.Token, WorkDir: chat.WorkDir,
		Running: sb.Status == sandboxstate.SandboxStatusRunning,
	}, chat, true
}

func (s *previewRecords) Session(sessionID string) (sandboxapi.PreviewBinding, bool) {
	row, _, ok := s.binding(context.Background(), sessionID, "")
	return row, ok
}

func (s *previewRecords) OwnedConversation(sessionID, user string) (sandboxapi.PreviewBinding, bool) {
	if user == "" {
		return sandboxapi.PreviewBinding{}, false
	}
	row, _, ok := s.binding(context.Background(), sessionID, user)
	return row, ok && row.Running
}

// ActiveWorkspace exposes file access and preview persistence for the same
// authorized conversation. It never wakes or selects a different sandbox.
func (s *Service) ActiveWorkspace(ctx context.Context, sessionID string) (attachments.Workspace, bool) {
	if s == nil {
		return attachments.Workspace{}, false
	}
	row, chat, ok := s.bindings.binding(ctx, sessionID, "")
	if !ok || !row.Running {
		return attachments.Workspace{}, false
	}
	w := attachments.Workspace{
		SessionID: row.SessionID, WorkDir: row.WorkDir,
		Pin: func(ctx context.Context, name string) error { return s.bindings.sessions.PinPreview(ctx, chat, name) },
	}
	if s.mgr != nil {
		w.Reader = func(ctx context.Context) (func(context.Context, string) (io.ReadCloser, error), error) {
			return s.mgr.ArtifactReader(ctx, row.Name)
		}
	}
	return w, true
}
