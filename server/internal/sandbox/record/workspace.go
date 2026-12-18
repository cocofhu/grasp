package record

import "github.com/cocofhu/grasp/internal/models"

// WorkspaceResident binds a specific workspace to its current live guest.
type WorkspaceResident struct {
	ID             uint
	Name           string
	Status         models.SandboxStatus
	CleanupPending bool
	WorkDir        string
}
