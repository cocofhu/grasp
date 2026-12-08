package services

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func (s *SandboxService) soloPlatformSpecs(row *sandboxapi.Resident) []sandbox.MCPServerSpec {
	return s.soloResident.platformMCP(row)
}

func (s *SandboxService) AlignSoloModelRoute(ctx context.Context, id uint, agent agentapi.Agent) (bool, error) {
	return s.soloResident.align(ctx, id, agent, nil)
}

// AlignSoloModelSelection applies a pinned selection during route rollback.
func (s *SandboxService) AlignSoloModelSelection(ctx context.Context, id uint, agent agentapi.Agent, selection sandboxapi.RouteSelection) (bool, error) {
	return s.soloResident.align(ctx, id, agent, &selection)
}
