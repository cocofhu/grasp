package session

import (
	"context"
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/agent-loop/execution/selection"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	modelcatalog "github.com/cocofhu/grasp/plugins/agent/modelconfig/api/catalog"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

// Resolve tool defaults once for this turn. Do not overwrite the user's
// Auto selection, or recalculate a completed turn during recovery.
func (s *Service) newTurnExecution(ctx context.Context, row *conversationapi.Session, started time.Time) *messageapi.ChatExecution {
	result := s.turnExecutionSnapshot(row, started)
	if result != nil {
		result.ReasoningEffort = s.selection.ExecutionEffort(ctx, row, result.ModelID, result.ReasoningEffort)
	}
	return result
}

func (s *Service) turnExecutionSnapshot(row *conversationapi.Session, started time.Time) *messageapi.ChatExecution {
	result := &messageapi.ChatExecution{AgentName: row.AgentName, ConfigurationID: selection.ConfigurationID(row),
		ModelID: selection.ModelID(row), ReasoningEffort: strings.TrimSpace(row.CurrentReasoningEffort), ServiceTier: strings.TrimSpace(row.CurrentServiceTier), StartedAt: started.UTC()}
	if agent, err := s.selection.Agent(row); err == nil {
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
