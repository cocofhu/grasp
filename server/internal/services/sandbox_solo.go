package services

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

type SoloSandboxOpts = sandboxapi.SoloSandboxOptions

func (s *SandboxService) OpenSoloSandbox(ctx context.Context, opts SoloSandboxOpts) (*sandboxapi.Resident, error) {
	return s.soloResident.open(ctx, opts)
}
