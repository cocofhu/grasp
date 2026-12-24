package resident

import (
	"context"

	sandboxops "github.com/cocofhu/grasp/plugins/sandbox/manager"
)

func (s *Service) loadTerminal(id uint) (sandboxops.TerminalTarget, error) {
	row, err := s.Get(id)
	if err != nil {
		return sandboxops.TerminalTarget{}, err
	}
	return sandboxops.TerminalTarget{
		Name: row.Name, Token: row.Token,
		Resume:     func(ctx context.Context) error { return s.resumeForAccess(ctx, row) },
		NotRunning: func(status string) error { return errSandboxNotRunning(status) },
	}, nil
}
