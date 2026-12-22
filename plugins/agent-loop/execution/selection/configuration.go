// Package selection prepares the effective Conversation Agent for a saved model group.
package selection

import (
	"fmt"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	modelapi "github.com/cocofhu/grasp/plugins/agent/modelconfig/api"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

// SelectConfiguration selects an effective Agent's bound group or, when
// enabled, any active saved group. It only constructs the execution view;
// the saved Agent is untouched.
func SelectConfiguration(catalog modelapi.Selection, agent agentapi.Agent, configurationID string) (agentapi.Agent, error) {
	id, _, _, backend, err := catalog.Accept(agent.ModelBinding, configurationID, "", "")
	if err != nil {
		return agentapi.Agent{}, err
	}
	if _, err := profile.ParseAcpBackend(string(backend)); err != nil {
		return agentapi.Agent{}, fmt.Errorf("selected model group: %w", err)
	}
	previousBackend := agent.AcpBackend
	agent.AcpBackend = backend
	agent.ModelBinding = modelrouting.ConfigurationReference(id)
	if agent.Layout.ConfigRoot == "" || agent.Layout.ConfigRoot == profile.DefaultConfigRootForBackend(previousBackend) {
		agent.Layout.ConfigRoot = profile.DefaultConfigRootForBackend(agent.AcpBackend)
	}
	return agent, nil
}
