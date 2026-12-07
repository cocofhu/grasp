package services

import (
	"context"

	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

func (s *SandboxService) loadTerminal(id uint) (sandboxapi.TerminalTarget, error) {
	row, err := s.Get(id)
	if err != nil {
		return sandboxapi.TerminalTarget{}, err
	}
	return sandboxapi.TerminalTarget{
		Name: row.Name, Token: row.Token,
		Resume:     func(ctx context.Context) error { return s.resumeForAccess(ctx, row) },
		NotRunning: func(status string) error { return errSandboxNotRunning(status) },
	}, nil
}
