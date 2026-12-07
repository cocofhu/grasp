package services

import (
	"context"

	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxops"
)

// OpenTerminal attaches an interactive PTY shell to a sandbox over SSH.
func (s *SandboxService) OpenTerminal(ctx context.Context, id uint) (*sandbox.SSHTerminal, error) {
	target, err := s.loadTerminal(id)
	if err != nil {
		return nil, err
	}
	return sandboxops.OpenTerminal(ctx, target, s.mgr)
}
