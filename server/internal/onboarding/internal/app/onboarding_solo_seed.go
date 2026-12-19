package app

import (
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/models"
)

func ensureOnboardingSolo(agentCatalog agentapi.Provisioning, loc onboardingLocale, configuration modelrouting.Configuration, ids []string, region string) (bool, error) {
	target := agentapi.SoloInstructions{Language: loc.Language, Content: loc.SoloAgentsMD}
	templates := make([]agentapi.SoloInstructions, 0, len(onboardingLocales))
	for _, template := range onboardingLocales {
		templates = append(templates, agentapi.SoloInstructions{Language: template.Language, Content: template.SoloAgentsMD})
	}
	return agentCatalog.EnsureOnboardingSolo(target, templates, func() agentapi.Agent {
		solo := agentapi.Agent{
			Name:         OnboardingSoloAgentName,
			Language:     string(loc.Language),
			AcpBackend:   configuration.Backend,
			ModelBinding: &modelrouting.AgentBinding{Kind: modelrouting.BindingConfiguration, ConfigurationID: configuration.ID, ConfigurationIDs: append([]string(nil), ids...)},
			Capabilities: &models.AgentCapabilities{Tools: []string{
				models.ToolAskQuestion, models.ToolAskForm, models.ToolSetArtifactPreview, models.ToolSetPreview,
				"read_artifact", "write_artifact", "list_artifacts", "upload_image_artifact", "get_history", "read_reference", "send_file", "upload_file_artifact", "send_artifact"}},
			Files: []agentapi.AgentFile{{Path: "AGENTS.md", Content: loc.SoloAgentsMD}},
			MCP:   soloDefaultMCP(),
			Env:   map[string]string{},
			Layout: agentapi.AgentLayout{
				ConfigRoot:   profile.DefaultConfigRootForBackend(configuration.Backend),
				WorkspaceDir: profile.DefaultWorkspaceDir,
			},
		}
		applyOnboardingAgentRegion(solo.Env, string(configuration.Backend), region)
		return solo
	})
}
