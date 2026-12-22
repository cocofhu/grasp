package store

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/conversation/records/api"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
)

func BindingFor(row *api.Session) api.ChatBinding {
	return api.ChatBinding{
		ID: row.ID, ProjectID: row.ProjectID, SpaceID: row.SpaceID, UserID: row.UserID, WorkDir: row.WorkDir,
		AgentName: row.AgentName, ChatID: row.ChatID, ToolToken: row.ToolToken, SandboxID: row.SandboxID,
		ChatVersion: row.ChatVersion, Closing: row.Status == models.ConversationStatusClosing,
		CurrentConfigurationID: row.CurrentConfigurationID, CurrentModelID: row.CurrentModelID, CurrentReasoningEffort: row.CurrentReasoningEffort, CurrentServiceTier: row.CurrentServiceTier,
		ContextResetPending: row.ContextResetPending, Language: row.Language(), Running: row.Status == models.ConversationStatusRunning,
	}
}

func (s *Records) ChatBinding(ctx context.Context, id string) (api.ChatBinding, error) {
	var row conversationschema.Conversation
	if err := s.db.For(ctx).WithContext(ctx).Where("id = ?", id).Take(&row).Error; err != nil {
		return api.ChatBinding{}, err
	}
	return BindingFor((*api.Session)(&row)), nil
}

// VisitWorkspaces captures each physical checkout once, even with several agents
// working in the same directory. The guest owner must match every session.
func (s *Records) VisitWorkspaces(ctx context.Context, id uint, projectID, user string, visit func(spaceID, dir string, repos []reporef.SessionRepo) error) error {
	var rows []conversationschema.Conversation
	err := s.db.For(ctx).WithContext(ctx).Where("sandbox_id = ? AND project_id = ? AND user_id = ? AND space_id <> ''", id, projectID, user).
		Select("space_id", "work_dir", "repos").Order("updated_at desc").Find(&rows).Error
	if err != nil {
		return err
	}

	seen := map[string]bool{}
	for _, row := range rows {
		if !seen[row.SpaceID] && len(row.Repos) > 0 {
			seen[row.SpaceID] = true
			if err := visit(row.SpaceID, row.WorkDir, row.Repos); err != nil {
				return err
			}
		}
	}
	return nil
}
