package api

import "github.com/cocofhu/grasp/internal/models"

// GuestTarget carries the identity and ownership of an authorized preview sandbox.
type GuestTarget struct {
	ID       uint
	Profile  string
	Purpose  models.SandboxPurpose
	RunID    string
	NodeID   string
	ThreadID string
}
