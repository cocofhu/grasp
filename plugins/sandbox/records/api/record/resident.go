package record

import (
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// Resident is the persisted input to a guest lifecycle operation.
// Sensitive fields and recovery internals are omitted from the JSON view.
type Resident struct {
	// KeepAlive protects this project from automatic idle reclaim.
	KeepAlive bool `json:"keepAlive"`
	// The unique project binding survives host sleep and gateway ID changes.
	ProjectID    string `gorm:"size:64;not null;uniqueIndex" json:"projectId,omitempty"`
	ProjectOwner string `gorm:"size:191;not null" json:"-"`

	GitBindingsFingerprint string `json:"-"`
	ID                     uint   `json:"id"`
	Name                   string `json:"name"`

	Status     sandboxstate.SandboxStatus     `json:"status"`
	StartState sandboxstate.SandboxStartState `json:"-"`
	// Service availability survives a pause. Each controller resolves its own adapters.
	SupportsACP bool `json:"-"`
	SupportsIDE bool `json:"-"`

	Repos               []reporef.SessionRepo             `json:"-"`
	Token               string                            `json:"-"`
	Error               string                            `json:"error,omitempty"`
	LastActiveAt        *time.Time                        `json:"lastActiveAt,omitempty"`
	ModelActiveAt       *time.Time                        `json:"modelActiveAt,omitempty"`
	RecoveryKind        sandboxstate.SandboxRecoveryKind  `json:"recoveryKind,omitempty"`
	RecoveryPhase       sandboxstate.SandboxRecoveryPhase `json:"-"`
	RecoveryPoints      []RecoveryPoint                   `json:"-"`
	WorkspaceLeases     WorkspaceLeases                   `json:"-"`
	PendingChatReleases []string                          `json:"-"`
	CleanupPending      bool                              `json:"cleanupPending,omitempty"`
	DestroyAt           *time.Time                        `json:"destroyAt,omitempty"`
	CreatedAt           time.Time                         `json:"createdAt"`
	UpdatedAt           time.Time                         `json:"updatedAt"`
}

const lateStartPrefix = "late:"

// NewLateStart reserves a key outside the UUID namespace of projects.
// This cleanup claim survives removal or reuse of the original project row.
func NewLateStart(reservation, name string) *Resident {
	return &Resident{
		ProjectID: lateStartPrefix + reservation, Name: name,
		Status: sandboxstate.SandboxStatusDeleting, StartState: sandboxstate.SandboxStartLate,
	}
}

// LateReservation recovers the correlation label to verify before cleanup.
func (row *Resident) LateReservation() string {
	if row.StartState != sandboxstate.SandboxStartLate || row.ProjectOwner != "" {
		return ""
	}
	if reservation, ok := strings.CutPrefix(row.ProjectID, lateStartPrefix); ok {
		return reservation
	}
	return ""
}

// HasProject requires both pieces of the persistent project binding.
func (row *Resident) HasProject() bool {
	return row != nil && row.ProjectID != "" && row.ProjectOwner != ""
}

// OwnedBy checks the project owner independently of any current conversation.
func (row *Resident) OwnedBy(user string) bool {
	return row.HasProject() && row.ProjectOwner == user
}

// MatchesProject verifies both parts of a binding before a caller uses a resident.
func (row *Resident) MatchesProject(projectID, owner string) bool {
	return row.OwnedBy(owner) && row.ProjectID == projectID
}

// LatestRecoveryPoint returns the newest point that remains available to restore.
func (row Resident) LatestRecoveryPoint() (RecoveryPoint, bool) {
	for _, p := range row.RecoveryPoints {
		if !p.Deleting {
			return p, true
		}
	}
	return RecoveryPoint{}, false
}

// RecoveryPoint is a successful workspace save. Deleting entries are
// never selected for restore; their keys remain until physical cleanup succeeds.
type RecoveryPoint struct {
	Key       string    `json:"key"`
	SHA256    string    `json:"sha256"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	Deleting  bool      `json:"deleting,omitempty"`
	// Only used to recheck a still-running guest after a failed Stop.
	WorkspaceStamp string `json:"workspaceStamp,omitempty"`
}

// WorkspaceLeases belongs to one resident. Multiple project operations may
// run together, but none can overlap the save and release of their guest.
type WorkspaceLeases struct {
	// Bootstrap grants authorize downloads only. They never block a writer.
	Bundles map[string]BundleGrant `json:"bundles,omitempty"`
	// External connections block automatic reclaim only. Explicit stops
	// can still take the writer while an IDE is connected.
	External      map[string]time.Time `json:"external,omitempty"`
	ExternalEnded time.Time            `json:"externalEnded,omitzero"`
	Users         map[string]time.Time `json:"users,omitempty"`
	Writer        string               `json:"writer,omitempty"`
	Until         time.Time            `json:"until"`
}

// ExternalCount ignores leases whose controller has stopped renewing them.
func (l WorkspaceLeases) ExternalCount(now time.Time) int {
	count := 0
	for _, until := range l.External {
		if until.After(now) {
			count++
		}
	}
	return count
}

func (l WorkspaceLeases) Releasing(now time.Time) bool {
	return l.Writer != "" && l.Until.After(now)
}
