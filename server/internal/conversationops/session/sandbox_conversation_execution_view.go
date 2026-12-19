package session

import (
	"context"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
	conversationapi "github.com/cocofhu/grasp/internal/conversation/api"
	modelcatalog "github.com/cocofhu/grasp/internal/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/internal/models"
)

// Resolve tool defaults once for this turn. Do not overwrite the user's
// Auto selection, or recalculate a completed turn during recovery.
func (s *ConversationService) newTurnExecution(ctx context.Context, row *conversationapi.Session, started time.Time) *models.ChatExecution {
	result := s.turnExecutionSnapshot(row, started)
	if result != nil {
		result.ReasoningEffort = s.resolveChatEffort(ctx, row, result.ModelID, result.ReasoningEffort)
	}
	return result
}

func (s *ConversationService) turnExecutionSnapshot(row *conversationapi.Session, started time.Time) *models.ChatExecution {
	result := &models.ChatExecution{AgentName: row.AgentName, ConfigurationID: chatConfigurationID(row),
		ModelID: chatModelID(row), ReasoningEffort: strings.TrimSpace(row.CurrentReasoningEffort), ServiceTier: strings.TrimSpace(row.CurrentServiceTier), StartedAt: started.UTC()}
	if agent, err := s.sessionAgent(row); err == nil {
		result.Backend = agent.AcpBackend
		result.ConfigurationID = agent.ModelBinding.ConfigurationID
		if result.ModelID == "" {
			if configuration, err := modelcatalog.NewConfigurations(s.db).Get(result.ConfigurationID); err == nil {
				result.ModelID = strings.TrimSpace(configuration.Binding.ModelID)
			}
		}
	}
	if result.Backend == clicatalog.BackendUnset {
		return nil
	}
	return result
}
