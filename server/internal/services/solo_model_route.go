package services

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
	"gorm.io/gorm"
)

// selectSoloConfiguration selects an effective Agent's bound group or, when
// enabled, any active saved group. It only constructs the execution view;
// the saved Agent is untouched.
func selectSoloConfiguration(db *gorm.DB, agent Agent, configurationID string) (Agent, error) {
	if err := modelrouting.ValidateConfigurationReference(agent.ModelBinding); err != nil {
		return Agent{}, soloWrap(err, http.StatusBadRequest, apperr.AgentModelConfigurationInvalid, err.Error(), nil)
	}
	id := strings.TrimSpace(configurationID)
	if id == "" {
		id = agent.ModelBinding.ConfigurationID
	}
	if !modelrouting.HasConfiguration(agent.ModelBinding, id) {
		return Agent{}, soloErr(http.StatusBadRequest, apperr.ConfigurationNotBound, "model group is not bound to the agent")
	}
	configuration, err := NewModelConfigurationService(db).Get(id)
	if err != nil || configuration.State != string(models.ModelRoutingStateActive) {
		return Agent{}, configurationUnavailable()
	}
	if _, err := ParseAcpBackend(configuration.Backend); err != nil {
		return Agent{}, fmt.Errorf("selected model group: %w", err)
	}
	previousBackend := agent.AcpBackend
	agent.AcpBackend = models.AcpBackend(configuration.Backend)
	agent.ModelBinding = modelrouting.ConfigurationReference(id)
	if agent.Layout.ConfigRoot == "" || agent.Layout.ConfigRoot == DefaultConfigRootForBackend(previousBackend) {
		agent.Layout.ConfigRoot = DefaultConfigRootForBackend(agent.AcpBackend)
	}
	return agent, nil
}

func chatConfigurationID(row *models.SoloSession) string {
	if row.CurrentModelSet {
		return strings.TrimSpace(row.CurrentConfigurationID)
	}
	return strings.TrimSpace(row.InitialConfigurationID)
}

func appliedChatConfigurationID(row *models.SoloSession) string {
	if row.AppliedModelSet {
		return strings.TrimSpace(row.AppliedConfigurationID)
	}
	return strings.TrimSpace(row.InitialConfigurationID)
}

func (s *SoloService) sessionAgent(row *models.SoloSession) (Agent, error) {
	if s.agents == nil {
		return Agent{}, fmt.Errorf("solo unavailable")
	}
	agent, ok := s.agents.Get(row.AgentName)
	if !ok {
		return Agent{}, agentNotFound(row.AgentName)
	}
	if s.sbx != nil {
		agent = s.sbx.effectiveAgent(agent)
	} else {
		agent = s.agents.Effective(agent)
	}
	return selectSoloConfiguration(s.db, agent, chatConfigurationID(row))
}

func (s *SoloService) defaultConfigurationID(name string) string {
	if s.agents == nil {
		return ""
	}
	agent, ok := s.agents.Get(name)
	if !ok {
		return ""
	}
	if s.sbx != nil {
		agent = s.sbx.effectiveAgent(agent)
	} else {
		agent = s.agents.Effective(agent)
	}
	if agent.ModelBinding == nil {
		return ""
	}
	return agent.ModelBinding.ConfigurationID
}
