package resident

import (
	"context"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

func (s *Service) soloPlatformSpecs(row *sandboxrecord.Resident) []sandbox.MCPServerSpec {
	return s.soloResident.platformMCP(row)
}

func (s *Service) AlignSoloModelRoute(ctx context.Context, id uint, agent agentapi.Agent) (bool, error) {
	return s.soloResident.align(ctx, id, agent, nil)
}

// AlignSoloModelSelection applies a pinned selection during route rollback.
func (s *Service) AlignSoloModelSelection(ctx context.Context, id uint, agent agentapi.Agent, selection sandboxapi.RouteSelection) (bool, error) {
	return s.soloResident.align(ctx, id, agent, &selection)
}
