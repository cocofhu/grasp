package driver

import (
	"context"
	"errors"
	"fmt"
	"path"
	"time"

	"github.com/cocofhu/grasp/link"
)

// ErrLogsUnsupported is returned by drivers that do not implement container
// log retrieval. Handlers map it to HTTP 501. Docker and kubernetes implement Logs;
// other/future drivers may still return this error.
var ErrLogsUnsupported = errors.New("sandbox logs not supported by this driver")

// SourceDir is the persistent clone directory next to the task workspace.
func SourceDir(workspace string) string { return path.Join(path.Dir(workspace), "source") }

const PausePendingCode = "pause_pending"

var ErrPausePending = errors.New("sandbox snapshot is still being saved")

// Sandbox lifecycle statuses reported by drivers.
type Status string

const (
	StatusRunning  Status = "running"
	StatusStopped  Status = "stopped"
	StatusNotFound Status = "not_found"
	StatusPending  Status = "pending"
	StatusError    Status = "error"
)

// ConfigInject describes an optional Docker host mount.
type ConfigInject struct {
	ConfigRoot string
	HostPath   string
}

// Resources are per-sandbox compute/storage limits (aligned with remote-dev).
// Zero fields mean "driver/config default". DiskGi applies to the k8s PVC;
// docker ignores DiskGi (host filesystem).
type Resources struct {
	CPUCores float64 // CPU limit in cores (e.g. 2, 0.5)
	MemoryMB int64   // memory limit in MiB
	DiskGi   int64   // data PVC size in GiB (kubernetes)
}

// Spec describes one sandbox to create. The image is a generic agent runner;
// all integration behavior rides through Env (e.g. GIT_REPOS, AGENT_PROVIDER,
// ROOT_PASSWORD, SSH_KEY, ACP_BRIDGE_PASSWORD). The gateway stays kind-agnostic.
type Spec struct {
	// RestoreRevision holds only a digest until the Server confirms the
	// saved project under its exclusive database lease.
	RestoreRevision string `json:"restoreRevision,omitempty"`

	// Bootstrap is a sealed read grant, never a provider environment variable.
	Bootstrap string `json:"bootstrap,omitempty"`
	// CreateID correlates an initial allocation with a late provider commit.
	CreateID string `json:"createId,omitempty"`
	// PendingResource identifies the current replacement step or an
	// unconfirmed prerequisite. Empty means the workload request.
	PendingResource string `json:"pendingResource,omitempty"`
	// An update can only affect the original object, even if its reply is lost.
	PendingUID string `json:"pendingUID,omitempty"`
	// Previous records the resources observed before a multi-step replacement.
	Previous *ReplacementInventory `json:"previous,omitempty"`
	// DeleteConfirmed survives a partial cleanup of a known generation.
	DeleteConfirmed bool `json:"deleteConfirmed,omitempty"`
	// ReinstallID is an opaque, non-secret identifier for an unconfirmed replacement.
	ReinstallID  string            `json:"reinstallId,omitempty"`
	ID           string            // gateway-assigned id (also seeds the resource name)
	Image        string            // container image ref
	Env          map[string]string // environment injected into the container
	WorkspaceDir string            // WORKSPACE_DIR inside the container
	Mounts       []string          // extra docker "-v host:container[:ro]" specs (docker only)
	Config       *ConfigInject     // optional rules/skills/mcp injection
	Labels       map[string]string // caller-supplied labels/metadata
	Resources    Resources         // CPU / memory / disk limits
}

// ResourceIdentity survives version changes, but never a name reuse.
type ResourceIdentity struct {
	UID         string
	CreateID    string
	ReinstallID string
}

// InFlightWrite identifies one outstanding request from an earlier
// allocation. An empty UID denotes a POST, not a conditional update.
type InFlightWrite struct {
	Resource string
	ResourceIdentity
}

// RetainedSecret identifies the verified binding before a conditional
// cold restore update. The corresponding UID and operation are in Resources.
type RetainedSecret struct {
	ResourceVersion string
	Binding         string
}

type ReplacementInventory struct {
	Resources map[string]ResourceIdentity
	Earlier   []InFlightWrite `json:"earlier,omitempty"`
	// Completed identifies resources from a settled operation. A rejection
	// settles the last write, but earlier steps may have created objects.
	Completed      *ResourceIdentity `json:"completed,omitempty"`
	RetainedSecret *RetainedSecret   `json:"retainedSecret,omitempty"`
}

// EarlierCreates returns only the requests which could recreate an object
// after all of the checked UIDs have been removed.
func (i *ReplacementInventory) EarlierCreates() []InFlightWrite {
	var posts []InFlightWrite
	for _, w := range i.Earlier {
		if w.UID == "" {
			posts = append(posts, w)
		}
	}
	return posts
}

// TrackedReinstaller checkpoints the original inventory and the next
// possible write before each step, including across owner failure.
type TrackedReinstaller interface {
	ReinstallTracked(ctx context.Context, spec Spec, keep bool, checkpoint func(Spec) error) error
}

// TrackedCreator checkpoints each write during initial creation and cold
// restore. An empty resource denotes Deployment. Only conditional updates
// carry the UID of the object that they can modify.
type TrackedCreator interface {
	CreateObserver
	CreateTracked(ctx context.Context, spec Spec, checkpoint func(resource, uid string) error) (*Handle, error)
}

// ReinstallValidator checks driver-specific options without changing any
// workload. The service calls it before issuing new Runtime credentials.
type ReinstallValidator interface {
	ValidateReinstall(spec Spec, preserveData bool) error
}

// ReinstallAdmitter acquires provider capacity and loads its journal before
// invoking commit. A failed commit must prevent all destructive calls.
type ReinstallAdmitter interface {
	ReinstallWithAdmission(ctx context.Context, spec Spec, keep bool, commit func(context.Context) error) error
}

// ErrCreateUncertain marks a dispatched creation whose result was lost.
var ErrCreateUncertain = errors.New("workload creation outcome is unknown")

// ErrReplacementRejected marks a replacement step that cannot commit
// later. It never describes a failed database checkpoint.
var ErrReplacementRejected = errors.New("replacement write rejected")

// ReplacementRejection carries only the driver's public resource kind,
// allowlisted reason and HTTP status. Keep the provider error in the
// error chain for classification without formatting it into the message.
type ReplacementRejection struct {
	Resource string
	Reason   string
	Code     int32
	Cause    error `json:"-"`
}

func (r *ReplacementRejection) Unwrap() []error {
	return []error{ErrReplacementRejected, r.Cause}
}

func (r *ReplacementRejection) Error() string {
	message := ErrReplacementRejected.Error() + " for " + r.Resource
	if r.Code == 0 {
		return message
	}
	if r.Reason == "" {
		return fmt.Sprintf("%s (HTTP %d)", message, r.Code)
	}
	return fmt.Sprintf("%s (HTTP %d %s)", message, r.Code, r.Reason)
}

// PendingWrite identifies an uncertain prerequisite of an allocation.
type PendingWrite struct {
	Resource string
	UID      string
	Cause    error
}

func (w *PendingWrite) Error() string   { return w.Cause.Error() }
func (w *PendingWrite) Unwrap() []error { return []error{ErrCreateUncertain, w.Cause} }

// CreateObserver checks ownership, binding and readiness without replaying
// a timed-out allocation. A nil handle means the creation is unconfirmed.
type CreateObserver interface {
	// CreateCommitted verifies the operation ID on the last requested resource.
	CreateCommitted(context.Context, Spec) (bool, error)
	ObserveCreate(context.Context, Spec) (*Handle, error)
}

// PendingCleaner confirms and removes the exact dispatched resource. A false
// result with no error means that the write has not been seen yet.
type PendingCleaner interface {
	DestroyPendingTracked(context.Context, Spec, func(Spec) error) (bool, error)
}

// ErrColdReady leaves the original operation eligible for adoption.
var ErrColdReady = errors.New("cold restore already has a ready workload")

// ColdRepair pairs a conditional removal with the inventory that proves
// which request committed. Persist the inventory before calling Remove.
type ColdRepair struct {
	Inventory *ReplacementInventory
	Remove    func(context.Context) error
}

type ColdRepairer interface {
	// A nil repair means that no Deployment has appeared yet.
	PrepareColdRepair(context.Context, Spec) (*ColdRepair, error)
	// RestoreInventory pins the prerequisites retained for the next attempt.
	RestoreInventory(context.Context, Spec) (*ReplacementInventory, error)
}

// ReinstallObserver reads the generation of the actual workload after an
// interrupted replacement. An old workload can still be running under the same ID.
type ReinstallObserver interface {
	ReinstallID(context.Context, string) (string, error)
}

// OrphanCollector can filter known IDs before contacting a remote provider.
// Each candidate is passed to the visitor as soon as its probe succeeds.
// Destruction is conditional on the same observed workload still existing.
type OrphanCollector interface {
	WalkOrphans(context.Context, map[string]struct{}, func(*Handle) error) error
	TryDestroyOrphan(context.Context, *Handle) (bool, error)
}

// Handle is the driver's view of a live sandbox.
type Handle struct {
	ID        string // gateway id
	Name      string // driver-native resource name
	Namespace string // k8s namespace (empty for docker)
	Status    Status // current lifecycle status
	// CreatedAt is when the underlying workload first appeared (zero if unknown).
	// Used by orphan GC age filtering.
	CreatedAt time.Time
	Revision  string // private journal version observed during inventory
}

// ExitInfo is the most recent termination of a sandbox's main container.
type ExitInfo struct {
	Reason    string    `json:"reason"` // OOMKilled | Error | Evicted | Completed | Exited
	ExitCode  int       `json:"exitCode"`
	OOMKilled bool      `json:"oomKilled"`
	Message   string    `json:"message,omitempty"`
	Restarts  int       `json:"restarts"`
	MemoryMB  int64     `json:"memoryMB,omitempty"` // memory limit in force, 0 if unknown
	At        time.Time `json:"at,omitempty"`
}

// ExitReporter is implemented by drivers that can say why a sandbox's main
// container last exited. LastExit returns (nil, nil) when it never has.
type ExitReporter interface {
	LastExit(ctx context.Context, id string) (*ExitInfo, error)
}

// StartOptions refreshes bootstrap inputs when restarting a retained workload
// or recreating a released one. Its saved workspace layout is unchanged.
type StartOptions struct {
	RuntimeBinding   string          `json:"runtimeBinding,omitempty"`
	Bootstrap        *link.Bootstrap `json:"bootstrap,omitempty"`
	BootstrapScript  string          `json:"bootstrapScript"`
	RuntimeURL       string          `json:"-"`
	RunnerGeneration string          `json:"-"`
	RuntimeHeaders   string          `json:"-"`
	// Cold recreation refreshes credentials/configuration from the control
	// plane without changing the saved workload's resources or mount layout.
	RestoreEnv     map[string]string `json:"restoreEnv,omitempty"`
	ReplaceEnvKeys []string          `json:"replaceEnvKeys,omitempty"`
}

// StartPreparer is implemented by cold-boot drivers. Snapshot-resume drivers
// keep their running environment and do not need bootstrap repair.
type StartPreparer interface {
	PrepareStart(context.Context, string, StartOptions) error
}

// StopOptions carries the caller's shared restore-point policy. It is not a
// gateway setting: Grasp supplies the same keep count used for file archives.
type StopOptions struct {
	BackupKeep int `json:"backupKeep"`
}

// CleanupPendingError distinguishes pending owned-resource cleanup from an
// allocated workload. WorkloadReleased follows the driver's provider contract;
// it does not claim that a remote host has finished physical disk reclamation.
type CleanupPendingError struct {
	WorkloadReleased bool
}

func (e *CleanupPendingError) Error() string { return "sandbox cleanup is still pending" }

// SnapshotRestorer distinguishes continuing a suspended process from
// restoring memory into a new provider instance.
type SnapshotRestorer interface {
	SnapshotReplacement(context.Context, string) (bool, error)
	StartSnapshot(context.Context, Spec) error
}

// NativeResumeRetrier refreshes credentials lost after a provider accepted
// Connect. Only an explicit start may finish the persisted operation.
type NativeResumeRetrier interface {
	RetryNativeResume(context.Context, Spec) (bool, error)
}

type SnapshotPauser interface {
	PauseSnapshot(context.Context, string, int) error
}

// NamespaceIdentity resolves the Kubernetes namespace in the live cluster.
// In-cluster API addresses and namespace names alone can coincide.
type NamespaceIdentity interface {
	NamespaceUID(context.Context) (string, error)
}

// Target identifies the control plane that owns the pool's workloads.
// It never contains provider access credentials.
type Target struct {
	Kind              string
	Endpoint          string
	SandboxOrigin     string `json:"-"`
	Namespace         string
	NamespaceIdentity NamespaceIdentity `json:"-"`
	Dialect           string
	CredentialID      string `json:"-"`
}

func TargetOf(d Driver) Target {
	// Store-only operations such as validating a release ticket need no
	// driver. They cannot claim a Kubernetes namespace.
	if d == nil {
		return Target{}
	}
	if t, ok := d.(interface{ Target() Target }); ok {
		return t.Target()
	}
	return Target{Kind: d.Name()}
}

// RunnerInventory shares provider observations only within one advisory list.
// It must not perform I/O until a matching route is found.
type RunnerInventory interface {
	WithRunnerInventory(context.Context) context.Context
}

// RunnerCommandVerifier scopes repeated checks on an established Session to
// its allocation. Registration and new streams always use full VerifyRunner.
type RunnerCommandVerifier interface {
	VerifyRunnerCommand(ctx context.Context, spec Spec) bool
}

// Driver owns resource lifecycle. Project services register with Grasp independently.
type Driver interface {
	// VerifyRunner proves that the current allocation is the sole running
	// writer for its saved workspace. A stale or incomplete view must fail.
	VerifyRunner(ctx context.Context, spec Spec) bool

	// Name returns the driver identifier ("docker" | "kubernetes").
	Name() string

	// Create provisions a sandbox and returns once the underlying resource is
	// created (not necessarily ready).
	// The service observes provider readiness.
	Create(ctx context.Context, spec Spec) (*Handle, error)

	// Start resumes a stopped sandbox (docker start / scale=1).
	Start(ctx context.Context, id string) error

	// Stop stops a sandbox but retains it for restart (docker stop / scale=0).
	Stop(ctx context.Context, id string) error

	// Destroy removes the sandbox and its resources (best effort).
	Destroy(ctx context.Context, id string) error

	// Reinstall rebuilds the sandbox workload. When preserveData is true, data
	// volumes (k8s PVC / docker anonymous volumes) are kept; otherwise they are
	// deleted before recreate. Shared host-mounted config (e.g. .cursor via
	// ConfigInject.HostPath) is never deleted by this call.
	Reinstall(ctx context.Context, spec Spec, preserveData bool) error

	// Get returns the current handle, refreshing status and endpoints.
	Get(ctx context.Context, id string) (*Handle, error)

	// List returns all sandboxes this driver manages (for reconcile).
	List(ctx context.Context) ([]*Handle, error)

	// Status returns just the lifecycle status of a sandbox.
	Status(ctx context.Context, id string) (Status, error)

	// Logs returns the sandbox PID1 combined stdout/stderr (non-follow).
	// tail limits the number of lines from the end; values <= 0 use a driver default.
	// Drivers that cannot provide logs return ErrLogsUnsupported.
	Logs(ctx context.Context, id string, tail int) (string, error)
}
