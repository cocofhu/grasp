package preview

import (
	"context"
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxstorage "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
)

type previewRecords struct {
	checkMembership func(context.Context, string) error
	sessions        conversationapi.PreviewSessions
	residents       sandboxstorage.Inventory
}

func (s *previewRecords) binding(sessionID, user string) (sandboxapi.PreviewBinding, conversationapi.ChatBinding, bool) {
	if s.sessions == nil || sessionID == "" {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	chat, err := s.sessions.ChatBinding(context.Background(), sessionID)
	if err != nil || !chat.Running || chat.ProjectID == "" ||
		chat.UserID == "" || user != "" && chat.UserID != user || chat.SandboxID == 0 {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	if s.checkMembership != nil && s.checkMembership(context.Background(), chat.UserID) != nil {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	sb, err := s.residents.Get(chat.SandboxID)
	if err != nil || sb.CleanupPending || !sb.OwnedBy(chat.UserID) || sb.ProjectID != chat.ProjectID ||
		strings.TrimSpace(sb.Name) == "" {
		return sandboxapi.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	return sandboxapi.PreviewBinding{
		ID: sb.ID, Name: sb.Name, Profile: chat.AgentName, SessionID: sessionID, Token: sb.Token, WorkDir: chat.WorkDir,
		Running: sb.Status == models.SandboxStatusRunning,
	}, chat, true
}

func (s *previewRecords) Session(sessionID string) (sandboxapi.PreviewBinding, lang.Tag, bool) {
	row, chat, ok := s.binding(sessionID, "")
	return row, lang.OrDefault(chat.Language), ok
}

func (s *previewRecords) OwnedConversation(sessionID, user string) (sandboxapi.PreviewBinding, bool) {
	if user == "" {
		return sandboxapi.PreviewBinding{}, false
	}
	row, _, ok := s.binding(sessionID, user)
	return row, ok && row.Running
}

func (s *previewRecords) PinConversationArtifact(sessionID, name string) error {
	row, chat, ok := s.binding(sessionID, "")
	if !ok || !row.Running {
		return errors.New("session is not active")
	}
	return s.sessions.PinPreview(context.Background(), chat, name)
}
