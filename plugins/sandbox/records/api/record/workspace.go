package record

import "github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"

// WorkspaceResident binds a specific workspace to its current live guest.
type WorkspaceResident struct {
	ID             uint
	Name           string
	Status         sandboxstate.SandboxStatus
	CleanupPending bool
	WorkDir        string
}
