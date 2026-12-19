package record

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

// Resident is the persisted input to a guest lifecycle operation.
// Sensitive fields and recovery internals are omitted from the JSON view.
type Resident struct {
	// The unique project binding survives host sleep and gateway ID changes.
	ProjectID    *string `gorm:"size:64;uniqueIndex" json:"projectId,omitempty"`
	ProjectOwner string  `gorm:"size:191" json:"-"`

	GitBindingsFingerprint string                        `json:"-"`
	ID                     uint                          `json:"id"`
	Name                   string                        `json:"name"`
	Profile                string                        `json:"profile"`
	Purpose                models.SandboxPurpose         `json:"purpose"`
	Status                 models.SandboxStatus          `json:"status"`
	StartState             models.SandboxStartState      `json:"-"`
	Host                   string                        `json:"-"`
	ACPPort                int                           `json:"-"`
	CodeServerPort         int                           `json:"-"`
	RepoURL                string                        `json:"repoUrl,omitempty"`
	Repos                  []models.SessionRepo          `json:"-"`
	RunID                  string                        `json:"runId,omitempty"`
	NodeID                 string                        `json:"nodeId,omitempty"`
	ThreadID               string                        `json:"threadId,omitempty"`
	PreviewArtifact        string                        `json:"-"`
	Token                  string                        `json:"-"`
	Error                  string                        `json:"error,omitempty"`
	LastActiveAt           *time.Time                    `json:"lastActiveAt,omitempty"`
	ModelActiveAt          *time.Time                    `json:"modelActiveAt,omitempty"`
	RecoveryKind           models.SandboxRecoveryKind    `json:"recoveryKind,omitempty"`
	RecoveryPhase          models.SandboxRecoveryPhase   `json:"-"`
	RecoveryPoints         []models.SandboxRecoveryPoint `json:"-"`
	CleanupPending         bool                          `json:"cleanupPending,omitempty"`
	DestroyAt              *time.Time                    `json:"destroyAt,omitempty"`
	CreatedAt              time.Time                     `json:"createdAt"`
	UpdatedAt              time.Time                     `json:"updatedAt"`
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
