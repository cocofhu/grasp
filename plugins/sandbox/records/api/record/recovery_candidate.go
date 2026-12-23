package record

import "github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"

// RecoveryCandidate describes the persisted intent observed by a recovery sweep.
type RecoveryCandidate struct {
	ID             uint
	Name           string
	Status         sandboxstate.SandboxStatus
	Phase          sandboxstate.SandboxRecoveryPhase
	CleanupPending bool
	RecoveryPoints []RecoveryPoint
}
