package app

import (
	"github.com/cocofhu/grasp/internal/agentcapabilities"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
)

func ensureDefaultAgent(agentCatalog agentapi.Provisioning, loc onboardingLocale, configuration modelrouting.Configuration, ids []string, region string) (bool, error) {
	target := agentapi.DefaultAgentInstructions{Language: loc.Language, Content: loc.DefaultAgentInstructions}
	templates := make([]agentapi.DefaultAgentInstructions, 0, len(onboardingLocales))
	for _, template := range onboardingLocales {
		templates = append(templates, agentapi.DefaultAgentInstructions{Language: template.Language, Content: template.DefaultAgentInstructions})
	}
	return agentCatalog.EnsureDefaultAgent(target, templates, func() agentapi.Agent {
		assistant := agentapi.Agent{
			Name:         DefaultAgentName,
			Language:     string(loc.Language),
			AcpBackend:   configuration.Backend,
			ModelBinding: &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: configuration.ID, ConfigurationIDs: append([]string(nil), ids...)},
			Capabilities: &models.AgentCapabilities{Tools: agentcapabilities.PresetTools()},
			Files:        []agentapi.AgentFile{{Path: "AGENTS.md", Content: loc.DefaultAgentInstructions}},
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
