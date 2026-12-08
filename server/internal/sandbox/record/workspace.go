package record

import "github.com/cocofhu/grasp/internal/models"

// WorkspaceResident identifies the recorded guest for workspace changes.
type WorkspaceResident struct {
	ID             uint
	Name           string
	NodeID         string
	Status         models.SandboxStatus
	CleanupPending bool
}

// WorkspaceCapture records the ownership and state of a guest before capture.
type WorkspaceCapture struct {
	WorkspaceResident
	Purpose  models.SandboxPurpose
	ThreadID string
	RunID    string
}
