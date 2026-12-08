package resident

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

type SoloSandboxOpts = sandboxapi.SoloSandboxOptions

func (s *Service) OpenSoloSandbox(ctx context.Context, opts SoloSandboxOpts) (*sandboxapi.Resident, error) {
	return s.soloResident.open(ctx, opts)
}
