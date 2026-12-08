package record

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// Resident is the persisted input to a guest lifecycle operation.
// Sensitive fields and recovery internals are omitted from the JSON view.
type Resident struct {
	ModelBindingFingerprint string                        `json:"-"`
	GitBindingsFingerprint  string                        `json:"-"`
	ID                      uint                          `json:"id"`
	Name                    string                        `json:"name"`
	Profile                 string                        `json:"profile"`
	Purpose                 models.SandboxPurpose         `json:"purpose"`
	Status                  models.SandboxStatus          `json:"status"`
	Host                    string                        `json:"-"`
	ACPPort                 int                           `json:"-"`
	CodeServerPort          int                           `json:"-"`
	RepoURL                 string                        `json:"repoUrl,omitempty"`
	Repos                   []models.SessionRepo          `json:"-"`
	RunID                   string                        `json:"runId,omitempty"`
	WorkflowID              string                        `json:"workflowId,omitempty"`
	WorkflowName            string                        `json:"workflowName,omitempty"`
	NodeID                  string                        `json:"nodeId,omitempty"`
	ThreadID                string                        `json:"threadId,omitempty"`
	PreviewArtifact         string                        `json:"-"`
	Shared                  bool                          `json:"shared,omitempty"`
	Token                   string                        `json:"-"`
	HomeDir                 string                        `json:"-"`
	Error                   string                        `json:"error,omitempty"`
	LastActiveAt            *time.Time                    `json:"lastActiveAt,omitempty"`
	ModelActiveAt           *time.Time                    `json:"modelActiveAt,omitempty"`
	RecoveryKind            models.SandboxRecoveryKind    `json:"recoveryKind,omitempty"`
	RecoveryPhase           models.SandboxRecoveryPhase   `json:"-"`
	RecoveryPoints          []models.SandboxRecoveryPoint `json:"-"`
	CleanupPending          bool                          `json:"cleanupPending,omitempty"`
	DestroyAt               *time.Time                    `json:"destroyAt,omitempty"`
	CreatedAt               time.Time                     `json:"createdAt"`
	UpdatedAt               time.Time                     `json:"updatedAt"`
}

// LatestRecoveryPoint returns the newest point that remains available to restore.
func (row Resident) LatestRecoveryPoint() (models.SandboxRecoveryPoint, bool) {
	for _, p := range row.RecoveryPoints {
		if !p.Deleting {
			return p, true
		}
	}
	return models.SandboxRecoveryPoint{}, false
}
