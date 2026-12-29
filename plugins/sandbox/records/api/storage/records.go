// Package storage exposes sandbox operations grouped by responsibility.
package storage

import (
	"context"
	"time"

	"gorm.io/gorm"

	sandboxapi "github.com/cocofhu/grasp/plugins/sandbox/records/api"
	sandboxrecord "github.com/cocofhu/grasp/plugins/sandbox/records/api/record"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	"github.com/cocofhu/grasp/plugins/sandbox/records/internal/store"
)

// Records binds the operations to one database handle.
type Records interface {
	Inventory
	Activity
	Capacity
	Startup
	Archives
	Recovery
	Residents
	Reconciliation
}

func NewRecords(db *gorm.DB) Records { return store.NewRecords(db) }

type Inventory interface {
	ResidentLookup
	GetOwned(ctx context.Context, id uint, owner string) (*sandboxrecord.Resident, error)
	ListOwned(ctx context.Context, owner string) ([]sandboxrecord.Resident, error)
	Get(id uint) (*sandboxrecord.Resident, error)
	DataPlanePassword(name string) string
	ByName(name string) (*sandboxrecord.Resident, error)
	IDByName(name string) uint
	HasResident(id uint) (bool, error)
}

type Activity interface {
	ActivityTime(context.Context) (time.Time, error)
	SetKeepAlive(context.Context, uint, bool, time.Time) error
	Touch(id uint, at time.Time) error
	MarkModelActivity(id uint, at time.Time) error
	BeginRemoval(id uint) error
	BeginOwnedRemoval(id uint, owner, name string) error
	MarkReleased(id uint) error
	Delete(id uint) error
}

type Capacity interface {
	Occupied() (int64, error)
	CountOccupied(ctx context.Context) (int64, error)
	InsertAdmitted(ctx context.Context, resident *sandboxrecord.Resident) error
	ReservationStatus(ctx context.Context, id uint, owner string) (sandboxstate.SandboxStatus, error)
	ReserveRecoveryInTransaction(ctx context.Context, id uint) error
	ReleaseOwnedRecovery(id uint, owner string) error

	// Deprecated: use ReserveRecoveryInTransaction after checking the writer and quota.
	ReserveRecovery(id uint) error
	// Deprecated: use ReleaseOwnedRecovery to reject a stale writer.
	ReleaseRecovery(id uint) error
}

type StartLeases interface {
	LockStartup(ctx context.Context, observed *sandboxrecord.Resident) error
	RejectStart(id uint, reservation, name, reason string) (bool, error)
	FinishRejectedStart(id uint, name string) (bool, error)
	RenewStartLease(ctx context.Context, id uint, reservation string) error
	ExpireStartLeases(ctx context.Context, ttl time.Duration) error
	RetainLateStart(ctx context.Context, reservation, name string) (*sandboxrecord.Resident, error)
	LateStartPending(ctx context.Context, row *sandboxrecord.Resident) (bool, error)
	FinishLateStart(ctx context.Context, row *sandboxrecord.Resident) error
}

type Startup interface {
	StartLeases
	AdoptPausedStart(id uint, reservation, name string) bool
	CheckStart(id uint, reservation, message string) error
	FailStart(id uint, reservation, message string, released bool) (bool, error)
	CompleteStart(id uint, reservation, name string, services sandboxapi.ResidentServices, gitFingerprint string, at time.Time) (bool, error)
	UpdatePulling(id uint) error
	UpdateCreating(id uint) error
	PendingStarts() ([]sandboxrecord.Resident, error)
}

type WorkspaceLeases interface {
	LockWorkspaceAdmission(ctx context.Context, id uint) error
	AcquireExternal(ctx context.Context, id uint, owner string, ttl time.Duration) error
	AcquireWorkspace(ctx context.Context, id uint, owner string, exclusive bool, ttl time.Duration) error
	CheckWorkspace(ctx context.Context, id uint, owner string) error
	RenewWorkspace(ctx context.Context, id uint, owner string, ttl time.Duration) error
	ReleaseWorkspace(ctx context.Context, id uint, owner string) error
}

type Archives interface {
	ReadArchive(name string) (string, error)
	SaveArchive(name, content string) error
	SaveRecoveryPoints(id uint, owner string, points []sandboxrecord.RecoveryPoint) error
	BeginSave(id uint, owner string, kind sandboxstate.SandboxRecoveryKind) error
	MarkReleasing(row *sandboxrecord.Resident, owner string, idleOnly bool) error
	StopAfterSave(id uint, owner string, kind sandboxstate.SandboxRecoveryKind, at time.Time) error
	StopAfterRelease(id uint, owner string) error
	RecordReclaimFailure(id uint, owner string, phase sandboxstate.SandboxRecoveryPhase, status, message string) error
}

type Resumption interface {
	DeferChatRelease(ctx context.Context, id uint, chatID string) error
	ConfirmChatReleases(ctx context.Context, id uint, chatIDs []string) error
	ResumeGuestAfterInterruptedSave(id uint, owner string) error
	RecordResumeFailure(id uint, owner string, status, message string) error
	RecordResumed(id uint, owner string, services sandboxapi.ResidentServices, gitFingerprint string, at time.Time) error
}

type Recovery interface {
	WorkspaceLeases
	Resumption
	RecoveryCandidates() ([]sandboxrecord.RecoveryCandidate, error)
	ReconcileRecovery(id uint, owner string, previous sandboxstate.SandboxStatus, kind sandboxstate.SandboxRecoveryKind, status, message string) error
	RecordCleanupFailure(id uint, message string, workloadReleased bool) error
}

type Residents interface {
	RunningOwnedIDs(ctx context.Context, owner string) ([]uint, error)
	RunningResidents() ([]sandboxrecord.Resident, error)
	IdleSweepResidents() ([]sandboxrecord.Resident, error)
	StartupResidents() ([]sandboxrecord.Resident, error)
	RecoveringResidents() ([]sandboxrecord.Resident, error)
	ProjectResident(ctx context.Context, projectOwner, projectID string) (*sandboxrecord.Resident, error)
	RetryProjectStart(ctx context.Context, reservation string, row *sandboxrecord.Resident) error
	RecordPaused(observed *sandboxrecord.Resident) bool
}

type Reconciliation interface {
	DeleteReleasedStart(ctx context.Context, row *sandboxrecord.Resident) error
	WithdrawFileRelease(id uint, owner string, points []sandboxrecord.RecoveryPoint) error
	ReconnectResident(observed *sandboxrecord.Resident, name string, services sandboxapi.ResidentServices) (bool, error)
	FailReconnect(observed *sandboxrecord.Resident, message string) (bool, error)
}
