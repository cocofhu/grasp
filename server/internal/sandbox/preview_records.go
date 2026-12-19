package sandbox

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox/api"
	"github.com/cocofhu/grasp/internal/sandbox/api/storage"
)

type previewRecords struct {
	sessions  conversationapi.PreviewSessions
	residents storage.Inventory
}

// NewPreviewRecords resolves a preview only for a chat's current project resident.
func NewPreviewRecords(db *gorm.DB, sessions conversationapi.PreviewSessions) api.PreviewRecords {
	return &previewRecords{sessions: sessions, residents: storage.NewRecords(db)}
}

func (s *previewRecords) binding(sessionID, user string) (api.PreviewBinding, conversationapi.ChatBinding, bool) {
	if s.sessions == nil || sessionID == "" {
		return api.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	chat, err := s.sessions.ChatBinding(context.Background(), sessionID)
	if err != nil || !chat.Running || chat.ProjectID == "" ||
		chat.UserID == "" || user != "" && chat.UserID != user || chat.SandboxID == 0 {
		return api.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	sb, err := s.residents.Get(chat.SandboxID)
	if err != nil || sb.CleanupPending || !sb.OwnedBy(chat.UserID) || *sb.ProjectID != chat.ProjectID ||
		strings.TrimSpace(sb.Name) == "" {
		return api.PreviewBinding{}, conversationapi.ChatBinding{}, false
	}
	return api.PreviewBinding{
		ID: sb.ID, Name: sb.Name, Profile: chat.AgentName, SessionID: sessionID, Token: sb.Token, WorkDir: chat.WorkDir,
		Running: sb.Status == models.SandboxStatusRunning,
	}, chat, true
}

func (s *previewRecords) Session(sessionID string) (api.PreviewBinding, lang.Tag, bool) {
	row, chat, ok := s.binding(sessionID, "")
	return row, lang.OrDefault(chat.Language), ok
}

func (s *previewRecords) OwnedConversation(sessionID, user string) (api.PreviewBinding, bool) {
	if user == "" {
		return api.PreviewBinding{}, false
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
