package sandbox

import (
	"context"
	"errors"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/sandbox/api"
	soloapi "github.com/cocofhu/grasp/internal/solo/api"
	"gorm.io/gorm"
)

type previewRecords struct {
	sessions  soloapi.PreviewSessions
	residents *Records
}

// NewPreviewRecords resolves a preview only for a chat's current project resident.
func NewPreviewRecords(db *gorm.DB, sessions soloapi.PreviewSessions) api.PreviewRecords {
	return &previewRecords{sessions: sessions, residents: NewRecords(db)}
}

func (s *previewRecords) binding(sessionID, user string) (api.PreviewBinding, soloapi.ChatBinding, bool) {
	if s.sessions == nil || sessionID == "" {
		return api.PreviewBinding{}, soloapi.ChatBinding{}, false
	}
	chat, err := s.sessions.ChatBinding(context.Background(), sessionID)
	if err != nil || !chat.Running || chat.ProjectID == "" ||
		chat.UserID == "" || user != "" && chat.UserID != user || chat.SandboxID == 0 {
		return api.PreviewBinding{}, soloapi.ChatBinding{}, false
	}
	sb, err := s.residents.Get(chat.SandboxID)
	if err != nil || sb.CleanupPending || sb.ProjectID == nil || *sb.ProjectID != chat.ProjectID ||
		sb.ProjectOwner != chat.UserID || strings.TrimSpace(sb.Name) == "" {
		return api.PreviewBinding{}, soloapi.ChatBinding{}, false
	}
	return api.PreviewBinding{
		ID: sb.ID, Name: sb.Name, Profile: chat.AgentName, RunID: sessionID, NodeID: models.SoloNodeID,
		ThreadID: sessionID, Token: sb.Token, WorkDir: chat.WorkDir,
		Running: sb.Status == models.SandboxStatusRunning, Solo: true,
	}, chat, true
}

func (s *previewRecords) SoloNode(sessionID, nodeID string) (api.PreviewBinding, lang.Tag, bool) {
	if nodeID != models.SoloNodeID {
		return api.PreviewBinding{}, lang.Default, false
	}
	row, chat, ok := s.binding(sessionID, "")
	return row, lang.OrDefault(chat.Language), ok
}

func (s *previewRecords) OwnedSolo(sessionID, user string) (api.PreviewBinding, bool) {
	if user == "" {
		return api.PreviewBinding{}, false
	}
	row, _, ok := s.binding(sessionID, user)
	return row, ok && row.Running
}

func (s *previewRecords) PinSoloArtifact(sessionID, nodeID, name string) error {
	row, chat, ok := s.binding(sessionID, "")
	if nodeID != models.SoloNodeID || !ok || !row.Running {
		return errors.New("session is not active")
	}
	return s.sessions.PinPreview(context.Background(), chat, name)
}
