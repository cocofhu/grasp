package app

import (
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

const defaultInstructions = "# Assistant\n\nWhen you need the user to choose or confirm something, call the grasp-tool `ask_question` tool with the options and mark the one you recommend; call `ask_form` when you need the user to fill in values. Then end the turn and wait for the user's answer in the UI. Do not call the coding tool's own AskQuestion: Grasp cannot answer it mid-turn, so the call fails.\n"

func ensureDefaultAgent(agentCatalog agentapi.Provisioning, configuration modelrouting.Configuration, ids []string, region string) error {
	return agentCatalog.EnsureDefaultAgent(func() agentapi.Agent {
		assistant := agentapi.Agent{
			Name: DefaultAgentName,

			AcpBackend:   configuration.Backend,
			ModelBinding: &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: configuration.ID, ConfigurationIDs: append([]string(nil), ids...)},
			Capabilities: &models.AgentCapabilities{Tools: grants.PresetTools()},
			Files:        []agentapi.AgentFile{{Path: "AGENTS.md", Content: defaultInstructions}},
			MCP:          defaultAgentMCP(),
			Env:          map[string]string{},
			Layout: agentapi.AgentLayout{
				ConfigRoot:   profile.DefaultConfigRootForBackend(configuration.Backend),
				WorkspaceDir: profile.DefaultWorkspaceDir,
			},
		}
		applyOnboardingAgentRegion(assistant.Env, string(configuration.Backend), region)
		return assistant
	})
}
