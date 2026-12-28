// Package schema defines the sandbox tables for a fresh installation.
package schema

import (
	"time"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Sandbox tracks one durable project allocation across guest replacements.
type Sandbox struct {
	// KeepAlive protects this project from automatic idle reclaim.
	KeepAlive bool `gorm:"not null;default:false" json:"keepAlive"`
	// The unique project binding survives host sleep and gateway ID changes.
	ProjectID    string `gorm:"size:64;not null;uniqueIndex" json:"projectId,omitempty"`
	ProjectOwner string `gorm:"size:191;not null" json:"-"`

	// The fingerprint identifies which Git credentials were installed.
	GitBindingsFingerprint string `json:"-"`
	ID                     uint   `gorm:"primaryKey" json:"id"`
	Name                   string `gorm:"size:191;uniqueIndex" json:"name"` // gateway allocation ID or start reservation

	Status     sandboxstate.SandboxStatus     `json:"status"` // pulling|creating|running|stopped|error
	StartState sandboxstate.SandboxStartState `gorm:"size:16;not null;default:''" json:"-"`
	// Service availability survives a pause. Each controller resolves its own adapters.
	SupportsACP bool `gorm:"not null;default:false" json:"-"`
	SupportsIDE bool `gorm:"column:supports_ide;not null;default:false" json:"-"`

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
	RecoveryKind sandboxstate.SandboxRecoveryKind `json:"recoveryKind,omitempty"`
	// RecoveryPhase distinguishes an unfinished archive from a verified save
	// whose workload release must be retried idempotently after a restart.
	RecoveryPhase   sandboxstate.SandboxRecoveryPhase `json:"-"`
	RecoveryPoints  []sandboxrecord.RecoveryPoint     `gorm:"serializer:json" json:"-"`
	WorkspaceLeases sandboxrecord.WorkspaceLeases     `gorm:"serializer:json" json:"-"`
	// A snapshot retains workers even if their conversations are deleted.
	PendingChatReleases []string   `gorm:"serializer:json" json:"-"`
	CleanupPending      bool       `gorm:"index;not null;default:false" json:"cleanupPending,omitempty"`
	DestroyAt           *time.Time `gorm:"-" json:"destroyAt,omitempty"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
}

// SandboxLog keeps the tail of the gateway log for an allocation after teardown.
type SandboxLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Name      string    `gorm:"size:191;uniqueIndex" json:"name"`   // gateway allocation ID or start reservation
	Content   string    `gorm:"serializer:filetext" json:"content"` // captured gateway output
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func Tables() []any {
	return []any{&Sandbox{}, &SandboxLog{}, &SandboxMetricBucket{}, &SandboxProjectService{}}
}

// SandboxMetricBucket is one UTC-aligned, replaceable aggregate.
type SandboxMetricBucket struct {
	ProjectID string `gorm:"primaryKey;size:64"`
	Step      int64  `gorm:"primaryKey;autoIncrement:false;index:metric_expiry"`
	Bucket    int64  `gorm:"primaryKey;autoIncrement:false;index:metric_expiry"`
	Summary   []byte
}

// SandboxProjectService retains the most recent execution receipt even if
// the client disconnects during dispatch. Revision fences all writers.
type SandboxProjectService struct {
	ID         string `gorm:"primaryKey;size:64"`
	ProjectID  string `gorm:"size:64;uniqueIndex:project_service_name"`
	Name       string `gorm:"size:128;uniqueIndex:project_service_name"`
	SpaceID    string `gorm:"size:64;index"`
	Actor      string
	Revision   uint64
	Definition []byte
	Epoch      string
	Allocation string
	UpdatedAt  time.Time
}
