package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// OpenTerminal wakes the accessible resident, verifies it and opens its PTY.
func OpenTerminal(ctx context.Context, target sandboxapi.TerminalTarget, gateway *sandbox.Manager) (*sandbox.SSHTerminal, error) {
	if err := target.Resume(ctx); err != nil {
		return nil, err
	}
	if status := gateway.Status(ctx, target.Name); status != string(models.SandboxObservationRunning) {
		return nil, target.NotRunning(status)
	}
	return gateway.ExecPTYWithToken(ctx, target.Name, target.Token, nil)
}
