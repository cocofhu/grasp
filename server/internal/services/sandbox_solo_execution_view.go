package services

import (
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/models"
)

// turnExecutionSnapshot is called once after alignment. row is this turn's
// frozen selection, which may already differ from the next queued turn's choice.
func (s *SoloService) turnExecutionSnapshot(row *models.SoloSession, sandboxID uint, started time.Time) *models.ChatExecution {
	result := &models.ChatExecution{AgentName: row.AgentName, ConfigurationID: chatConfigurationID(row),
		ModelID: chatModelID(row), ReasoningEffort: strings.TrimSpace(row.CurrentReasoningEffort), ServiceTier: strings.TrimSpace(row.CurrentServiceTier), StartedAt: started.UTC()}
	if s.sbx != nil && s.modelAlign == nil {
		if applied, ok := s.sbx.PreparedExecution(sandboxID, result.ModelID); ok {
			result.Backend, result.ModelID = applied.Backend, applied.ModelID
			if applied.HasConfiguration {
				result.ConfigurationID = applied.ConfigurationID
			}
		}
		if result.Backend != clicatalog.BackendUnset {
			return result
		}
	}
	// A reattached sandbox or test aligner may not retain the prepared bundle.
	// Resolve only the frozen route, never reload the session's current choice.
	if agent, err := s.sessionAgent(row); err == nil {
		result.Backend = agent.AcpBackend
		result.ConfigurationID = agent.ModelBinding.ConfigurationID
		if result.ModelID == "" {
			if configuration, err := modelconfig.NewConfigurations(s.db).Get(result.ConfigurationID); err == nil {
				result.ModelID = strings.TrimSpace(configuration.Binding.ModelID)
			}
		}
	}
	if result.Backend == clicatalog.BackendUnset {
		return nil
	}
	return result
}
