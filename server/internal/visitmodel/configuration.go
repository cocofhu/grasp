// Package visitmodel prepares the effective Solo Agent for a saved model group.
package visitmodel

import (
	"fmt"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/modelconfig"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"gorm.io/gorm"
)

// SelectConfiguration selects an effective Agent's bound group or, when
// enabled, any active saved group. It only constructs the execution view;
// the saved Agent is untouched.
func SelectConfiguration(db *gorm.DB, agent agentapi.Agent, configurationID string) (agentapi.Agent, error) {
	id, _, _, backend, err := modelconfig.NewSelection(db).Accept(agent.ModelBinding, configurationID, "", "")
	if err != nil {
		return agentapi.Agent{}, err
	}
	if _, err := agentcatalog.ParseAcpBackend(string(backend)); err != nil {
		return agentapi.Agent{}, fmt.Errorf("selected model group: %w", err)
	}
	previousBackend := agent.AcpBackend
	agent.AcpBackend = backend
	agent.ModelBinding = modelrouting.ConfigurationReference(id)
	if agent.Layout.ConfigRoot == "" || agent.Layout.ConfigRoot == agentcatalog.DefaultConfigRootForBackend(previousBackend) {
		agent.Layout.ConfigRoot = agentcatalog.DefaultConfigRootForBackend(agent.AcpBackend)
	}
	return agent, nil
}
