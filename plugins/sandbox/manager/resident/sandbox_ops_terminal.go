package resident

import (
	"context"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

// OpenTerminal attaches an interactive PTY shell to a sandbox over SSH.
func (s *Service) OpenTerminal(ctx context.Context, id uint) (*gateway.SSHTerminal, error) {
	target, err := s.loadTerminal(id)
	if err != nil {
		return nil, err
	}
	return sandboxops.OpenTerminal(ctx, target, s.mgr)
}
