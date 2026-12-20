package sandboxops

import (
	"context"

	"github.com/cocofhu/grasp/internal/gateway"
	"github.com/cocofhu/grasp/internal/models"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"
)

// OpenTerminal wakes the accessible resident, verifies it and opens its PTY.
func OpenTerminal(ctx context.Context, target sandboxapi.TerminalTarget, manager *gateway.Manager) (*gateway.SSHTerminal, error) {
	if err := target.Resume(ctx); err != nil {
		return nil, err
	}
	if status := manager.Status(ctx, target.Name); status != string(models.SandboxObservationRunning) {
		return nil, target.NotRunning(status)
	}
	return manager.ExecPTYWithToken(ctx, target.Name, target.Token, nil)
}
