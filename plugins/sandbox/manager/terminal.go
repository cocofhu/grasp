package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// TerminalTarget describes the resident whose accessible workspace will be opened.
type TerminalTarget struct {
	Name, Token string
	Resume      func(context.Context) error
	NotRunning  func(string) error
}

// OpenTerminal wakes the accessible resident, verifies it and opens its PTY.
func OpenTerminal(ctx context.Context, target TerminalTarget, manager *gateway.Manager) (*gateway.SSHTerminal, error) {
	if err := target.Resume(ctx); err != nil {
		return nil, err
	}
	if status := manager.Status(ctx, target.Name); status != string(sandboxstate.SandboxObservationRunning) {
		return nil, target.NotRunning(status)
	}
	return manager.ExecPTYWithToken(ctx, target.Name, target.Token, nil)
}
