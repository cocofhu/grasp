package api

import "github.com/cocofhu/grasp/internal/models"

// RecoveryCandidate describes the persisted intent observed by a recovery sweep.
type RecoveryCandidate struct {
	ID                uint
	Name              string
	RunID             string
	NodeID            string
	ThreadID          string
	Purpose           models.SandboxPurpose
	Status            models.SandboxStatus
	Phase             models.SandboxRecoveryPhase
	CleanupPending    bool
	HasRecoveryPoints bool
}

// AgentLanguageScope identifies the Agent language owner for a resident.
type AgentLanguageScope struct {
	Solo     bool
	ThreadID string
	RunID    string
	NodeID   string
}
