package record

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
)

// Resident is the persisted input to a guest lifecycle operation.
// Sensitive fields and recovery internals are omitted from the JSON view.
type Resident struct {
	// KeepAlive protects this project from automatic idle reclaim.
	KeepAlive bool `json:"keepAlive"`
	// The unique project binding survives host sleep and gateway ID changes.
	ProjectID    *string `gorm:"size:64;uniqueIndex" json:"projectId,omitempty"`
	ProjectOwner string  `gorm:"size:191" json:"-"`

	GitBindingsFingerprint string `json:"-"`
	ID                     uint   `json:"id"`
	Name                   string `json:"name"`
	Profile                string `json:"profile"`

	Status         models.SandboxStatus     `json:"status"`
	StartState     models.SandboxStartState `json:"-"`
	Host           string                   `json:"-"`
	ACPPort        int                      `json:"-"`
	CodeServerPort int                      `json:"-"`

	Repos          []reporef.SessionRepo         `json:"-"`
	Token          string                        `json:"-"`
	Error          string                        `json:"error,omitempty"`
	LastActiveAt   *time.Time                    `json:"lastActiveAt,omitempty"`
	ModelActiveAt  *time.Time                    `json:"modelActiveAt,omitempty"`
	RecoveryKind   models.SandboxRecoveryKind    `json:"recoveryKind,omitempty"`
	RecoveryPhase  models.SandboxRecoveryPhase   `json:"-"`
	RecoveryPoints []models.SandboxRecoveryPoint `json:"-"`
	CleanupPending bool                          `json:"cleanupPending,omitempty"`
	DestroyAt      *time.Time                    `json:"destroyAt,omitempty"`
	CreatedAt      time.Time                     `json:"createdAt"`
	UpdatedAt      time.Time                     `json:"updatedAt"`
}

// HasProject requires both pieces of the persistent project binding.
func (row *Resident) HasProject() bool {
	return row != nil && row.ProjectID != nil && *row.ProjectID != "" && row.ProjectOwner != ""
}

// OwnedBy checks the project owner independently of any current conversation.
func (row *Resident) OwnedBy(user string) bool {
	return row.HasProject() && row.ProjectOwner == user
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
