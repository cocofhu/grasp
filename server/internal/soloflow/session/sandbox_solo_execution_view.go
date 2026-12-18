package session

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
