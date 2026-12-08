package services

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func (s *SandboxService) soloPlatformSpecs(row *sandboxapi.Resident) []sandbox.MCPServerSpec {
	return s.soloResident.platformMCP(row)
}

func (s *SandboxService) AlignSoloModelRoute(ctx context.Context, id uint, agent agentapi.Agent) (bool, error) {
	return s.soloResident.align(ctx, id, agent, nil)
}

func (s *SandboxService) alignSoloModelRoute(ctx context.Context, id uint, agent agentapi.Agent, rollbackSelection *models.SoloSession) (bool, error) {
	if rollbackSelection == nil {
		return s.soloResident.align(ctx, id, agent, nil)
	}
	selection := &sandboxapi.RouteSelection{
		ConfigurationID: chatConfigurationID(rollbackSelection), ModelID: chatModelID(rollbackSelection),
		ReasoningEffort: rollbackSelection.CurrentReasoningEffort, ServiceTier: rollbackSelection.CurrentServiceTier,
	}
	return s.soloResident.align(ctx, id, agent, selection)
}
