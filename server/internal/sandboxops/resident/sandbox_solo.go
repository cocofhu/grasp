package resident

import (
	"context"

	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/record"
	"github.com/cocofhu/grasp/internal/soloflow"
)

type SoloSandboxOpts = soloflow.SoloSandboxOptions

func (s *Service) OpenSoloSandbox(ctx context.Context, opts SoloSandboxOpts) (*sandboxrecord.Resident, error) {
	return s.soloResident.open(ctx, opts)
}
