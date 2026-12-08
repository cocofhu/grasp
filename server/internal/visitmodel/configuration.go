package visitmodel

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"gorm.io/gorm"
)

// SelectConfiguration selects an effective Agent's bound group or, when
// enabled, any active saved group. It only constructs the execution view;
// the saved Agent is untouched.
func SelectConfiguration(db *gorm.DB, agent agentapi.Agent, configurationID string) (agentapi.Agent, error) {
	if err := modelrouting.ValidateConfigurationReference(agent.ModelBinding); err != nil {
		return agentapi.Agent{}, apperr.Wrap(err, http.StatusBadRequest, apperr.AgentModelConfigurationInvalid, err.Error(), nil)
	}
	id := strings.TrimSpace(configurationID)
	if id == "" {
		id = agent.ModelBinding.ConfigurationID
	}
	if !modelrouting.HasConfiguration(agent.ModelBinding, id) {
		return agentapi.Agent{}, apperr.New(http.StatusBadRequest, apperr.ConfigurationNotBound, "model group is not bound to the agent", nil)
	}
	configuration, err := modelconfig.NewConfigurations(db).Get(id)
	if err != nil || configuration.State != modelrouting.RoutingActive {
		return agentapi.Agent{}, apperr.NewConfigurationUnavailable()
	}
	if _, err := agentcatalog.ParseAcpBackend(string(configuration.Backend)); err != nil {
		return agentapi.Agent{}, fmt.Errorf("selected model group: %w", err)
	}
	previousBackend := agent.AcpBackend
	agent.AcpBackend = configuration.Backend
	agent.ModelBinding = modelrouting.ConfigurationReference(id)
	if agent.Layout.ConfigRoot == "" || agent.Layout.ConfigRoot == agentcatalog.DefaultConfigRootForBackend(previousBackend) {
		agent.Layout.ConfigRoot = agentcatalog.DefaultConfigRootForBackend(agent.AcpBackend)
	}
	return agent, nil
}
