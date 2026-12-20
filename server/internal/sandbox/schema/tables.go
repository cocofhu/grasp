// Package schema defines the sandbox tables for a fresh installation.
package schema

import (
	"time"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/repositories/api/reporef"
	sandboxrecord "github.com/cocofhu/grasp/internal/sandbox/api/record"
)

// Sandbox tracks one durable project allocation across guest replacements.
type Sandbox struct {
	// KeepAlive protects this project from automatic idle reclaim.
	KeepAlive bool `gorm:"not null;default:false" json:"keepAlive"`
	// The unique project binding survives host sleep and gateway ID changes.
	ProjectID    *string `gorm:"size:64;uniqueIndex" json:"projectId,omitempty"`
	ProjectOwner string  `gorm:"size:191" json:"-"`

	// The fingerprint identifies which Git credentials were installed.
	GitBindingsFingerprint string `json:"-"`
	ID                     uint   `gorm:"primaryKey" json:"id"`
	Name                   string `gorm:"size:191;uniqueIndex" json:"name"` // docker container name
	Profile                string `json:"profile"`

	Status         models.SandboxStatus     `json:"status"` // pulling|creating|running|stopped|error
	StartState     models.SandboxStartState `gorm:"size:16;not null;default:''" json:"-"`
	Host           string                   `json:"-"`
	ACPPort        int                      `json:"-"`
	CodeServerPort int                      `json:"-"`

	// Repos holds initial repository bindings for the default workspace.
	Repos []reporef.SessionRepo `gorm:"serializer:json" json:"-"`
	Token string                `json:"-"`

	// Error carries the startup failure reason when Status == "error".
	Error string `json:"error,omitempty"`
	// LastActiveAt records work in the project. List and health polls leave it unchanged.
	LastActiveAt *time.Time `gorm:"index" json:"lastActiveAt,omitempty"`
	// ModelActiveAt is when a model turn last ran or ended here, or when the
	// environment became ready. Idle reclaim and memory trim count from it;
	// pages, IDE, preview and terminal traffic never move it.
	ModelActiveAt *time.Time `json:"modelActiveAt,omitempty"`
	// RecoveryKind is "files" or "snapshot". RecoveryPoints are committed
	// archives; pending object deletions remain durable until they succeed.
	RecoveryKind models.SandboxRecoveryKind `json:"recoveryKind,omitempty"`
	// RecoveryPhase distinguishes an unfinished archive from a verified save
	// whose workload release must be retried idempotently after a restart.
	RecoveryPhase   models.SandboxRecoveryPhase   `json:"-"`
	RecoveryPoints  []sandboxrecord.RecoveryPoint `gorm:"serializer:json" json:"-"`
	WorkspaceLeases sandboxrecord.WorkspaceLeases `gorm:"serializer:json" json:"-"`
	CleanupPending  bool                          `gorm:"index;not null;default:false" json:"cleanupPending,omitempty"`
	DestroyAt       *time.Time                    `gorm:"-" json:"destroyAt,omitempty"`
	CreatedAt       time.Time                     `json:"createdAt"`
	UpdatedAt       time.Time                     `json:"updatedAt"`
}

// SandboxLog is an archived snapshot of a sandbox container's stdout/stderr
// (docker logs), captured just before the container is torn down so the raw
// startup/exec output survives for post-mortem troubleshooting (e.g. a failed
// git clone). Keyed by container name.
type SandboxLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"size:191;uniqueIndex" json:"name"`   // docker container name
	Content   string    `gorm:"serializer:filetext" json:"content"` // captured docker logs (tail-capped)
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func Tables() []any { return []any{&Sandbox{}, &SandboxLog{}} }
