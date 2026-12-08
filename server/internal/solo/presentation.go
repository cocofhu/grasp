package solo

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/solo/api"
)

// PresentSession selects the saved fields that can be returned to the client.
func PresentSession(row *models.SoloSession) api.SessionRecord {
	return api.SessionRecord{
		ID: row.ID, UserID: row.UserID, Title: row.Title, AgentName: row.AgentName,
		AgentLanguage: row.AgentLanguage, InitialModelID: row.InitialModelID, InitialConfigurationID: row.InitialConfigurationID,
		CurrentModelID: row.CurrentModelID, CurrentModelSet: row.CurrentModelSet, CurrentConfigurationID: row.CurrentConfigurationID,
		ReasoningEffort: row.CurrentReasoningEffort, ServiceTier: row.CurrentServiceTier, ModelNotice: row.ModelNotice,
		Repos: row.Repos, SandboxID: row.SandboxID, Status: row.Status, Error: row.Error, KeepAlive: row.KeepAlive, Restarts: row.Restarts,
		LastActiveAt: row.LastActiveAt, ClosedAt: row.ClosedAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// PresentMessages selects the transcript's wire fields, including existing nil
// and empty slice representations.
func PresentMessages(rows []models.SoloMessage) []api.Message {
	if rows == nil {
		return nil
	}
	out := make([]api.Message, len(rows))
	for i, row := range rows {
		out[i] = api.Message{
			TurnID: row.TurnID, Files: row.Files, ID: row.ID, SessionID: row.SessionID,
			Role: row.Role, Content: row.Content, Images: row.Images, Annotations: row.Annotations, Events: row.Events,
			EventsTruncated: row.EventsTruncated, References: row.References, Questions: row.Questions, Forms: row.Forms,
			Status: row.Status, Error: row.Error, Usage: row.Usage, UsageByModel: row.UsageByModel,
			Execution: row.Execution, DurationMs: row.DurationMs, CreatedAt: row.CreatedAt,
		}
	}
	return out
}
