package services

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// OpenTerminal attaches an interactive PTY shell to a sandbox over SSH.
func (s *SandboxService) OpenTerminal(ctx context.Context, id uint) (*sandbox.SSHTerminal, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if err := s.resumeForAccess(ctx, row); err != nil {
		return nil, err
	}
	if status := s.mgr.Status(ctx, row.Name); status != string(models.SandboxObservationRunning) {
		return nil, errSandboxNotRunning(status)
	}
	return s.mgr.ExecPTYWithToken(ctx, row.Name, row.Token, nil)
}
