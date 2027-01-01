package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/logging"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

// destroyDriverTimeout bounds best-effort workload teardown on DELETE.
const destroyDriverTimeout = 2 * time.Minute

// ErrLogsUnsupported is returned when the configured driver cannot retrieve
// container logs. Handlers map it to 501. Docker and kubernetes implement Logs;
// the mapping remains for any driver that still returns driver.ErrLogsUnsupported.
var ErrLogsUnsupported = driver.ErrLogsUnsupported

// Config tunes the service orchestration.
type Config struct {
	// PeerTransport supplies the private dialer and trust roots for HTTPS control upgrades.
	PeerTransport *http.Transport
	Delivery      *Delivery
	Pool          Pool
	Image         string
	WorkspaceDir  string
	// FinalizeTimeout bounds async readiness (provider observation).
	FinalizeTimeout time.Duration
	// Resources is the default/max policy for per-sandbox CPU/memory/disk.
	Resources config.ResourcePolicy
	// OrphanGCInterval is how often SweepOrphans runs when RunOrphanGC is used.
	OrphanGCInterval time.Duration
	// OrphanGCMinAge skips live workloads younger than this during orphan sweeps.
	OrphanGCMinAge time.Duration
}

// imageEnsurer is optionally implemented by drivers that can inspect/pull
// images before Create (docker). Kubernetes leaves pulls to kubelet.
type imageEnsurer interface {
	ImagePresent(ctx context.Context, image string) (bool, error)
	PullImage(ctx context.Context, image string) error
}

// SandboxService orchestrates the single configured driver and the store.
type SandboxService struct {
	runners link.Registry
	drv     driver.Driver
	store   *store.Store
	cfg     Config

	// imagePullMu + imagePullWait dedupe concurrent pulls of the same image
	// so multiple Creates share one docker pull (plan g2.2 / f9).
	imagePullMu    sync.Mutex
	imagePullWait  map[string]*imagePullFlight
	lifecycleLocks sync.Map
	fileStops      sync.Map
	deleteCursor   atomic.Pointer[string]
	retryInventory atomic.Bool
	retryProbes    sync.Map // local sandbox ID -> preparation ID, or empty for a general probe
	// Process-local attempts distinguish an active async handoff from a
	// creating record left behind by an earlier crashed gateway process.
	provisioning sync.Map
	workers      sync.WaitGroup
	workerMu     sync.Mutex
	draining     bool
	workCtx      context.Context
	cancelWork   context.CancelFunc
}

type imagePullFlight struct {
	done chan struct{}
	err  error
}

// New builds a SandboxService.
func New(drv driver.Driver, st *store.Store, cfg Config) *SandboxService {
	if cfg.WorkspaceDir == "" {
		cfg.WorkspaceDir = "/root/workspace"
	}
	if cfg.FinalizeTimeout == 0 {
		cfg.FinalizeTimeout = 5 * time.Minute
	}
	workCtx, cancelWork := context.WithCancel(context.Background())
	return &SandboxService{
		workCtx:       workCtx,
		cancelWork:    cancelWork,
		drv:           drv,
		store:         st,
		cfg:           cfg,
		imagePullWait: map[string]*imagePullFlight{},
	}
}

// Drain is called after HTTP admission and periodic work have stopped. Give
// in-flight creates a chance to commit, then leave unfinished rows for recovery.
func (s *SandboxService) Drain(ctx context.Context) error {
	s.workerMu.Lock()
	s.draining = true
	s.workerMu.Unlock()
	s.runners.Close()
	defer s.cancelWork()
	done := make(chan struct{})
	go func() { s.workers.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		s.cancelWork()
		// Allow cancelled provider requests to release their coordination locks
		// before the driver and database connections are closed.
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		return ctx.Err()
	}
}

func (s *SandboxService) handoff(guard *cluster.Guard, id string, attempt *provisioningAttempt, run func(context.Context)) {
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	if s.draining {
		s.finishProvisioning(id, attempt)
		guard.Release()
		return
	}
	s.workers.Go(func() {
		defer guard.Release()
		defer s.finishProvisioning(id, attempt)
		if !s.ownsProvisioning(id, attempt) {
			return
		}
		life, cancel := context.WithCancel(guard.Lifetime)
		defer cancel()
		stop := context.AfterFunc(s.workCtx, cancel)
		defer stop()
		run(life)
	})
}

// CreateRequest is the caller-supplied sandbox creation input.
type CreateRequest struct {
	Bootstrap    *link.Bootstrap
	Env          map[string]string
	Labels       map[string]string
	WorkspaceDir string
	Mounts       []string
	Config       *driver.ConfigInject
	Image        string // override image (optional; wins over provider mapping)
	// Provider selects the agent CLI. When set, the gateway injects
	// AGENT_PROVIDER into the sandbox env when the caller did not set it.
	Provider string
	// Resources are optional per-sandbox limits; zeros use gateway defaults.
	CPUCores float64
	MemoryMB int64
	DiskGi   int64
}

// Create persists a "creating" record and returns immediately (HTTP 202).
// Driver provisioning (Namespace/Secret/PVC/Deployment/LB or docker run) and
// readiness finalize run in the background under FinalizeTimeout — same contract
// as Reinstall. This avoids hanging clients when the apiserver/CSI/storage is slow.
func (s *SandboxService) Create(ctx context.Context, req CreateRequest) (*models.Sandbox, error) {
	if err := store.ValidateLabels(req.Labels); err != nil {
		return nil, err
	}
	image := req.Image
	if image == "" {
		image = s.cfg.Image
	}
	if s.cfg.Delivery != nil && req.Bootstrap == nil && (image == s.cfg.Image || s.drv.Name() == "e2b") {
		return nil, ErrBootstrapRequired
	}
	cpu, mem, disk, err := s.cfg.Resources.Resolve(image, req.CPUCores, req.MemoryMB, req.DiskGi)
	if err != nil {
		return nil, err
	}

	if err := s.verifyTarget(ctx); err != nil {
		return nil, err
	}
	id := uuid.NewString()[:12]
	workspace := req.WorkspaceDir
	if workspace == "" {
		workspace = req.Env["WORKSPACE_DIR"]
	}
	if workspace == "" {
		workspace = s.cfg.WorkspaceDir
	}
	workspace, err = cleanWorkspaceDir(workspace)
	if err != nil {
		return nil, err
	}

	sb := &models.Sandbox{
		ID:        id,
		Name:      id,
		Namespace: driver.TargetOf(s.drv).Namespace,
		Status:    models.StatusCreating,
		Image:     image,
		CPUCores:  cpu,
		MemoryMB:  mem,
		DiskGi:    disk,
	}
	env := maps.Clone(req.Env)
	if env == nil {
		env = map[string]string{}
	}
	req.Labels = maps.Clone(req.Labels)
	if req.Labels == nil {
		req.Labels = map[string]string{}
	}
	if _, provided := req.Labels["grasp.gateway.id"]; !provided {
		req.Labels["grasp.gateway.id"] = s.cfg.Pool.ID
	}
	if err := s.cfg.Pool.attach(id, env, req.Labels); err != nil {
		return nil, err
	}
	if _, supplied := env["WORKSPACE_DIR"]; supplied {
		env["WORKSPACE_DIR"] = workspace
	}
	// When a provider is requested, make the sandbox select it at runtime too:
	// set AGENT_PROVIDER unless the caller already provided it via env.
	if req.Provider != "" {
		if _, ok := env["AGENT_PROVIDER"]; !ok {
			env["AGENT_PROVIDER"] = req.Provider
		}
	}
	sb.SetLabels(req.Labels)
	spec := driver.Spec{
		ID: id, Image: image, Env: env,
		WorkspaceDir: workspace, Mounts: req.Mounts, Config: req.Config, Labels: req.Labels,
		Resources: driver.Resources{CPUCores: cpu, MemoryMB: mem, DiskGi: disk},
	}
	if err := s.issueBoot(&spec, req.Bootstrap, true); err != nil {
		return nil, err
	}
	sb.SetEnv(spec.Env)
	if err := saveSpec(sb, spec); err != nil {
		return nil, err
	}
	persistCtx, persistCancel := context.WithTimeout(ctx, 8*time.Second)
	defer persistCancel()
	log.Info().Str("sandbox_id", id).Msg("persist creating record")
	guard, err := s.acquire(persistCtx, id, true)
	if err != nil {
		return nil, err
	}
	attempt := s.beginProvisioning(id)
	_, tracked := s.drv.(driver.TrackedCreator)
	attempt.dispatchingCreate.Store(tracked)
	if err := s.store.Create(guard.Context, sb); err != nil {
		guard.Release()
		s.finishProvisioning(id, attempt)
		log.Error().Err(err).Str("sandbox_id", id).Msg("persist creating record failed")
		return nil, fmt.Errorf("persist creating record: %w", err)
	}
	requestLog := log.Ctx(ctx)
	requestLog.Info().Str("sandbox_id", id).Msg("persist creating record ok")

	// Detach from the request context so ingress/client cancel cannot leave a
	// half-applied Deployment/PVC without a matching store error flip.
	s.handoff(guard, id, attempt, func(life context.Context) {
		life = requestLog.WithContext(life)
		current, err := s.store.Get(life, id)
		if err != nil {
			s.deferProbe(id)
			return
		}
		if current.Status != models.StatusCreating {
			return
		}
		bg, cancel := context.WithTimeout(life, s.cfg.FinalizeTimeout)
		defer cancel()
		log.Ctx(life).Info().
			Str("sandbox_id", id).
			Float64("cpu_cores", cpu).
			Int64("memory_mb", mem).
			Int64("disk_gi", disk).
			Msg("sandbox provision starting")
		if err := s.ensureImageBeforeCreate(bg, current, image); err != nil {
			s.fail(life, id, fmt.Sprintf("pull image: %v", err))
			return
		}
		h, err := s.dispatchCreate(bg, current, &spec)
		attempt.dispatchingCreate.Store(false)
		if err != nil {
			s.allocationFailed(life, current, spec, fmt.Errorf("create: %w", err))
			return
		}
		cur, getErr := s.store.Get(life, id)
		if getErr != nil {
			s.deferProbe(id)
			log.Error().Err(getErr).Str("sandbox_id", id).Msg("create: reload after provision failed")
			return
		}
		cur.Name = h.Name
		cur.Namespace = h.Namespace
		if spec.CreateID != "" {
			finishGeneration(&spec)
			if err := saveSpec(cur, spec); err != nil {
				s.deferProbe(id)
				return
			}
		}
		if !s.persist(life, cur, "persist create provisional status") {
			s.deferProbe(id)
			return
		}
		s.finalize(life, id)
	})

	return sb, nil
}

// ensureImageBeforeCreate pulls the runtime image when missing. Sets store
// status to pulling for the duration so GET /sandboxes/:id reports a distinct
// phase. Concurrent Creates for the same image share one pull.
func (s *SandboxService) ensureImageBeforeCreate(ctx context.Context, sb *models.Sandbox, image string) error {
	ensurer, ok := s.drv.(imageEnsurer)
	if !ok || strings.TrimSpace(image) == "" {
		return nil
	}
	present, err := ensurer.ImagePresent(ctx, image)
	if err != nil {
		return err
	}
	if present {
		return nil
	}

	// Keep the caller's optimistic version current through both transitions.
	sb.Status, sb.Error = models.StatusPulling, ""
	if err := s.store.Save(ctx, sb); err != nil {
		return err
	}
	log.Info().Str("sandbox_id", sb.ID).Str("image", image).Msg("sandbox image pull starting")
	if err := s.pullImageOnce(ctx, image, ensurer); err != nil {
		return err
	}
	sb.Status = models.StatusCreating
	if err := s.store.Save(ctx, sb); err != nil {
		return err
	}
	log.Info().Str("sandbox_id", sb.ID).Str("image", image).Msg("sandbox image pull ok")
	return nil
}

func (s *SandboxService) pullImageOnce(ctx context.Context, image string, ensurer imageEnsurer) error {
	s.imagePullMu.Lock()
	if s.imagePullWait == nil {
		s.imagePullWait = map[string]*imagePullFlight{}
	}
	if f, ok := s.imagePullWait[image]; ok {
		s.imagePullMu.Unlock()
		select {
		case <-f.done:
			return f.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	f := &imagePullFlight{done: make(chan struct{})}
	s.imagePullWait[image] = f
	s.imagePullMu.Unlock()

	err := ensurer.PullImage(ctx, image)

	s.imagePullMu.Lock()
	f.err = err
	delete(s.imagePullWait, image)
	close(f.done)
	s.imagePullMu.Unlock()
	return err
}

// finalize observes provider readiness independently of Runtime registration.
func (s *SandboxService) finalize(life context.Context, id string) {
	ctx, cancel := context.WithTimeout(life, s.cfg.FinalizeTimeout)
	defer cancel()

	s.finalizeRuntime(ctx, life, id)
}

func (s *SandboxService) fail(ctx context.Context, id, msg string) {
	if ctx.Err() != nil {
		return
	}
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		log.Error().Err(err).Str("sandbox_id", id).Msg("fail: load sandbox failed")
		return
	}
	sb.Status = models.StatusError
	sb.Error = msg
	s.persist(ctx, sb, "persist error status")
	log.Ctx(ctx).Error().Str("sandbox_id", id).Msg("sandbox failed")
}

// persist writes sb and records any store error (logging-spec: never silence failures).
func (s *SandboxService) persist(ctx context.Context, sb *models.Sandbox, msg string) bool {
	err := s.store.Save(ctx, sb)
	logging.SaveErr(err, msg, map[string]any{"sandbox_id": sb.ID, "status": sb.Status})
	// Local gateways only revisit deferred IDs after startup. A failed
	// restore can leave earlier writes even after its own request settled.
	if sb.WorkloadReleased && sb.Status == models.StatusError && !pendingCreate(sb) {
		s.deferProbe(sb.ID)
	}
	return err == nil
}

// CloseReservation prevents an unacknowledged create from arriving after
// its Server releases capacity. Accepted guests retain their reservation.
func (s *SandboxService) CloseReservation(ctx context.Context, installation, name string) (bool, error) {
	return s.store.CloseReservation(ctx, installation, name)
}

// Get returns a sandbox record, refreshing endpoints if it is running.
func (s *SandboxService) Get(id string) (*models.Sandbox, error) {
	return s.store.Get(context.Background(), id)
}

// ListFilter is the store filter exposed at the service boundary.
type ListFilter = store.ListFilter

// List returns sandbox records matching filter.
func (s *SandboxService) List(filter ListFilter) ([]models.Sandbox, error) {
	return s.store.List(context.Background(), filter)
}

// lookup resolves a sandbox by id, then by driver-native name.
func (s *SandboxService) lookup(ctx context.Context, idOrName string) (*models.Sandbox, error) {
	sb, err := s.store.Get(ctx, idOrName)
	if err == nil {
		return sb, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	return s.store.GetByName(ctx, idOrName)
}

// ErrReinstallRejected is a synchronous validation failure. No new
// credentials or replacement intent have been persisted.
var ErrReinstallRejected = errors.New("unsupported reinstall request")

// Reinstall rebuilds the sandbox workload. preserveData keeps the data PVC
// (kubernetes) / anonymous volumes (docker); workspace wipe deletes them.
// Host-mounted shared config (ConfigInject.HostPath / .cursor) is never removed.
func (s *SandboxService) Reinstall(ctx context.Context, id string, preserveData bool) error {
	guard, lockErr := s.acquire(ctx, id, true)
	if lockErr != nil {
		return lockErr
	}
	ctx = guard.Context
	handed := false
	defer func() {
		if !handed {
			guard.Release()
		}
	}()
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if sb.Status == models.StatusDeleting || sb.Status == models.StatusStopping || (sb.WorkloadReleased && !(preserveData && awaitingCreate(sb))) {
		return fmt.Errorf("restore the sandbox before reinstalling")
	}
	if _, active := s.provisioning.Load(id); active || sb.Status == models.StatusCreating || sb.Status == models.StatusPulling {
		return fmt.Errorf("sandbox provisioning is in progress")
	}
	spec, err := s.specForStart(sb)
	if err != nil {
		return err
	}
	if err := s.verifyTarget(ctx); err != nil {
		return err
	}
	if sb.WorkloadReleased {
		err := s.startCold(guard, sb, spec, driver.StartOptions{}, true)
		if errors.Is(err, ErrRestoreInputs) {
			return fmt.Errorf("%w: %w", ErrReinstallRejected, err)
		}
		handed = err == nil
		return err
	}
	// Keep both halves of the old grant together during preparation. The
	// replacement allocation and batch become authoritative at dispatch.
	original := spec
	spec.Env = maps.Clone(original.Env)
	if err := s.prepareReinstallBoot(&spec); err != nil {
		return err
	}
	if validator, ok := s.drv.(driver.ReinstallValidator); ok {
		if err := validator.ValidateReinstall(spec, preserveData); err != nil {
			return fmt.Errorf("%w: %w", ErrReinstallRejected, err)
		}
	}
	// Record acceptance without rotating the original Runtime binding.
	prep := &reinstallPreparation{ID: uuid.NewString(), PreviousStatus: sb.Status}
	if err := saveIntent(sb, original, prep); err != nil {
		return err
	}
	sb.Status, sb.Error = models.StatusCreating, ""
	attempt := &provisioningAttempt{reinstall: true}
	s.provisioning.Store(id, attempt)
	if err := s.store.Save(ctx, sb); err != nil {
		// The write may have committed before the connection failed.
		if s.store.C == nil {
			s.retryProbes.Store(id, prep.ID)
		}
		s.finishProvisioning(id, attempt)
		return err
	}
	s.retryProbes.Delete(id)
	handed = true
	s.handoff(guard, id, attempt, func(life context.Context) {
		bg, cancel := context.WithTimeout(life, s.cfg.FinalizeTimeout)
		defer cancel()
		current, err := s.store.Get(bg, id)
		if err != nil {
			s.deferReplacement(id, err)
			return
		}
		if current.Status != models.StatusCreating || !preparing(current, prep.ID) {
			return
		}
		if err := s.ensureImageBeforeCreate(bg, current, spec.Image); err != nil {
			s.abortPreparation(life, current, fmt.Sprintf("pull image: %v", err))
			return
		}
		if _, tracked := s.drv.(driver.TrackedReinstaller); tracked {
			rememberEarlierWrite(&spec)
		}
		spec.CreateID, spec.PendingResource, spec.PendingUID = "", "", ""
		spec.ReinstallID = prep.ID
		sent, err := s.dispatchReplacement(bg, current, spec, preserveData)
		if !sent {
			log.Warn().Err(err).Str("sandbox_id", id).Msg("reinstall stopped before provider dispatch")
			s.cancelUnsent(life, current, prep.ID)
			return
		}
		if err != nil {
			var write *driver.PendingWrite
			if errors.As(err, &write) || errors.Is(err, driver.ErrReplacementRejected) {
				// Keep the prior inventory even on rejection. Only a write
				// with an uncertain result still needs a confirmation.
				spec, loadErr := loadSpec(current)
				if loadErr != nil {
					s.deferReplacement(id, loadErr)
					return
				}
				current.Status = models.StatusError
				if write != nil {
					// The pre-write checkpoint already identifies the exact request.
					current.Error = errUnconfirmedReinstall.Error()
				} else {
					if spec.Previous != nil {
						spec.Previous.Completed = &driver.ResourceIdentity{ReinstallID: spec.ReinstallID}
					}
					current.Error = replacementRejectionMessage(err)
				}
				if err := saveSpec(current, spec); err != nil {
					s.deferReplacement(id, err)
				} else if !s.persist(life, current, "persist pending replacement write") {
					s.deferProbe(id)
				}
				return
			}
			// A lost reply may hide a successful replacement. Use a fresh
			// deadline under the same guard and never replay the operation.
			log.Warn().Err(err).Str("sandbox_id", id).Msg("checking uncertain reinstall result")
			probe, stop := context.WithTimeout(life, s.cfg.FinalizeTimeout)
			defer stop()
			if life.Err() != nil || !s.recoverReplacement(probe, current) {
				return
			}
		} else if err := s.confirmReplacement(life, current); err != nil {
			s.deferReplacement(id, err)
			return
		}
		s.finalize(life, id)
	})
	return nil
}

// Only the typed rejection is safe to publish. Wrappers around the
// sentinel may contain the request or the full provider response.
func replacementRejectionMessage(err error) string {
	if rejection, ok := errors.AsType[*driver.ReplacementRejection](err); ok {
		return rejection.Error()
	}
	return driver.ErrReplacementRejected.Error()
}

// Status returns the live driver status of a sandbox.
func (s *SandboxService) Status(ctx context.Context, id string) (driver.Status, error) {
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if active, ok := s.provisioning.Load(id); ok {
		attempt := active.(*provisioningAttempt)
		if attempt.reinstall || (sb.Status == models.StatusCreating && attempt.dispatchingCreate.Load()) {
			return driver.StatusPending, nil
		}
	}
	if expected := readinessBinding(sb); expected != "" {
		guard, err := s.acquire(ctx, id, false)
		if err != nil || guard == nil {
			return driver.StatusPending, err
		}
		defer guard.Release()
		return s.checkReadiness(guard.Context, sb, expected)
	}
	if sb.Status == models.StatusError && (pendingReinstall(sb) || pendingCreate(sb)) {
		return driver.StatusError, nil
	}
	if (sb.Status == models.StatusCreating || sb.Status == models.StatusPulling) && (s.store.C != nil || pendingReinstall(sb) || pendingCreate(sb)) {
		return driver.StatusPending, nil
	}
	if sb.Status == models.StatusDeleting && sb.WorkloadReleased {
		return driver.StatusStopped, nil
	}
	if sb.Status == models.StatusStopping || sb.Status == models.StatusDeleting {
		return driver.StatusPending, nil
	}
	if sb.WorkloadReleased && sb.Status == models.StatusStopped {
		return driver.StatusStopped, nil
	}
	attempt, _ := s.provisioning.Load(id)
	st, err := s.drv.Status(ctx, id)
	if err != nil {
		return st, err
	}
	if a, ok := attempt.(*provisioningAttempt); s.store.C == nil && ok && a.recovery != nil {
		s.observeRecovery(ctx, a, st, false)
	} else {
		s.syncObservedStatus(ctx, sb, st, false)
	}
	return st, nil
}

// syncObservedStatus records lifecycle changes the provider made on its own,
// such as an expiry pause or kill, so List stops reporting a stale running.
// Creating and pulling records belong to finalize and are left alone, and the
// update applies only if no lifecycle call changed or deleted the record since.
func (s *SandboxService) syncObservedStatus(ctx context.Context, sb *models.Sandbox, st driver.Status, held bool) {
	next, reason := "", ""
	switch {
	case st == driver.StatusStopped && sb.Status == models.StatusRunning:
		next = models.StatusStopped
	case st == driver.StatusRunning && sb.Status == models.StatusStopped:
		next = models.StatusRunning
	case st == driver.StatusNotFound && (sb.Status == models.StatusRunning || sb.Status == models.StatusStopped):
		next, reason = models.StatusError, "resource not found"
	default:
		return
	}
	if !held {
		guard, err := s.acquire(ctx, sb.ID, false)
		if err != nil {
			log.Warn().Err(err).Str("sandbox_id", sb.ID).Msg("guard observed status")
			return
		}
		if guard == nil {
			return
		}
		defer guard.Release()
		ctx = guard.Context
	}
	changed, err := s.store.TransitionStatus(ctx, sb, next, reason)
	if err != nil {
		log.Warn().Err(err).Str("sandbox_id", sb.ID).Msg("persist observed status")
		return
	}
	if changed {
		log.Info().Str("sandbox_id", sb.ID).Str("from", sb.Status).Str("to", next).Msg("sandbox status changed outside the gateway")
	}
}

// Logs returns combined PID1 stdout/stderr for a sandbox (non-follow, tailed).
// The sandbox must exist in the control-plane store; drivers that do not
// support logs return ErrLogsUnsupported.
func (s *SandboxService) Logs(ctx context.Context, id string, tail int) (string, error) {
	sb, err := s.lookup(ctx, id)
	if err != nil {
		return "", err
	}
	if tail <= 0 {
		tail = 5000
	}
	out, err := s.drv.Logs(ctx, sb.ID, tail)
	if err != nil {
		if errors.Is(err, driver.ErrLogsUnsupported) {
			return "", ErrLogsUnsupported
		}
		return "", err
	}
	return out, nil
}

// LastExit reports why the sandbox's main container last exited; nil when it
// never has or the driver cannot tell.
func (s *SandboxService) LastExit(ctx context.Context, id string) (*driver.ExitInfo, error) {
	sb, err := s.lookup(ctx, id)
	if err != nil {
		return nil, err
	}
	r, ok := s.drv.(driver.ExitReporter)
	if !ok {
		return nil, nil
	}
	return r.LastExit(ctx, sb.ID)
}

// SweepOrphans destroys driver workloads that have no matching store record.
// Workloads younger than OrphanGCMinAge (when set and CreatedAt is known) are
// skipped to avoid racing create/read-replica lag.
func (s *SandboxService) SweepOrphans(ctx context.Context) (int, error) {
	records, err := s.store.List(ctx, ListFilter{})
	if err != nil {
		return 0, fmt.Errorf("list store records: %w", err)
	}
	known := make(map[string]struct{}, len(records))
	for i := range records {
		known[records[i].ID] = struct{}{}
	}

	removed := 0
	visit := func(h *driver.Handle) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if h == nil || h.ID == "" {
			return nil
		}
		if _, ok := known[h.ID]; ok {
			return nil
		}
		if s.cfg.OrphanGCMinAge > 0 && !h.CreatedAt.IsZero() && time.Since(h.CreatedAt) < s.cfg.OrphanGCMinAge {
			log.Debug().
				Str("sandbox_id", h.ID).
				Str("name", h.Name).
				Dur("age", time.Since(h.CreatedAt)).
				Msg("orphan gc: skip young workload")
			return nil
		}
		deleted, err := s.sweepOne(ctx, h)
		if deleted {
			removed++
		}
		return err
	}
	if collector, ok := s.drv.(driver.OrphanCollector); ok {
		err := collector.WalkOrphans(ctx, known, visit)
		return removed, err
	}
	live, listErr := s.drv.List(ctx)
	if listErr != nil {
		listErr = fmt.Errorf("list driver workloads: %w", listErr)
	}
	// Partial results are only candidates. Each one still goes through
	// the locked store recheck and the driver's ownership checks.
	for _, h := range live {
		if err := visit(h); err != nil {
			return removed, errors.Join(listErr, err)
		}
	}
	return removed, listErr
}

func (s *SandboxService) sweepOne(ctx context.Context, h *driver.Handle) (bool, error) {
	guard, err := s.acquire(ctx, h.ID, false)
	if err != nil || guard == nil {
		return false, err
	}
	defer guard.Release()
	// Re-check under the same lifecycle guard that admission uses. Only a
	// confirmed absence authorizes deletion. A database error stops the sweep.
	if _, err := s.store.Get(guard.Context, h.ID); err == nil {
		return false, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return false, fmt.Errorf("recheck orphan %s: %w", h.ID, err)
	}
	if err := s.verifyTarget(guard.Context); err != nil {
		return false, err
	}
	log.Info().Str("sandbox_id", h.ID).Str("name", h.Name).Str("driver", s.drv.Name()).Msg("orphan gc: destroying workload with no store record")
	bg, cancel := context.WithTimeout(guard.Context, destroyDriverTimeout)
	defer cancel()
	var deleted bool
	if collector, ok := s.drv.(driver.OrphanCollector); ok {
		deleted, err = collector.TryDestroyOrphan(bg, h)
	} else {
		deleted, err = s.tryDestroy(bg, h.ID)
	}
	if err != nil {
		log.Warn().Err(err).Str("sandbox_id", h.ID).Msg("orphan gc: destroy failed")
	}
	return deleted && err == nil, nil
}

// Provider maintenance may already hold a separate lock for this guest.
func (s *SandboxService) tryDestroy(ctx context.Context, id string) (bool, error) {
	if provider, ok := s.drv.(interface {
		TryDestroy(context.Context, string) (bool, error)
	}); ok {
		return provider.TryDestroy(ctx, id)
	}
	return true, s.drv.Destroy(ctx, id)
}

// RunOrphanGC periodically calls SweepOrphans until ctx is cancelled.
func (s *SandboxService) RunOrphanGC(ctx context.Context) {
	interval := s.cfg.OrphanGCInterval
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	log.Info().
		Dur("interval", interval).
		Dur("min_age", s.cfg.OrphanGCMinAge).
		Msg("orphan gc started")

	run := func() {
		s.store.C.Periodic(ctx, "orphan-gc", interval*3/4, func(ctx context.Context) {
			s.retryDeletes(ctx)
			c, cancel := context.WithTimeout(ctx, destroyDriverTimeout+30*time.Second)
			defer cancel()
			n, err := s.SweepOrphans(c)
			if err != nil {
				log.Error().Err(err).Msg("orphan gc sweep failed")
				return
			}
			log.Info().Int("removed", n).Msg("orphan gc sweep complete")
		})
	}

	run()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Info().Msg("orphan gc stopped")
			return
		case <-t.C:
			run()
		}
	}
}

func (s *SandboxService) reconcilePendingLaunch(ctx context.Context, sb *models.Sandbox) bool {
	if expected := readinessBinding(sb); expected != "" {
		if _, err := s.checkReadiness(ctx, sb, expected); err != nil {
			s.deferProbe(sb.ID)
		}
		return true
	}
	if awaitingCreate(sb) {
		s.recoverCreate(ctx, sb)
		return true
	}
	return false
}

func (s *SandboxService) reconcileOne(ctx context.Context, id string) {
	// A slow provision already owns reconciliation for this process. Do not
	// make startup recovery wait behind its readiness/network operations.
	if _, active := s.provisioning.Load(id); active {
		return
	}
	guard, err := s.acquire(ctx, id, false)
	if err != nil || guard == nil {
		s.deferProbe(id)
		return
	}
	defer guard.Release()
	ctx = guard.Context
	if _, active := s.provisioning.Load(id); active {
		return
	}
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.retryProbes.Delete(id)
		} else {
			s.deferProbe(id)
		}
		return
	}
	if expected, ok := s.retryProbes.LoadAndDelete(id); ok && expected != "" && !preparing(sb, expected.(string)) {
		return
	}
	if err := s.checkNamespace(sb); err != nil {
		log.Warn().Err(err).Str("sandbox_id", id).Msg("skip mismatched workload")
		return
	}
	// Only the lifecycle operation itself can confirm save/delete completion.
	if sb.Status == models.StatusDeleting || sb.Status == models.StatusStopping {
		return
	}
	if s.reconcilePendingLaunch(ctx, sb) {
		return
	}
	if sb.WorkloadReleased {
		switch sb.Status {
		case models.StatusStopped, models.StatusError:
			s.reconcileArchive(ctx, sb)
		case models.StatusCreating, models.StatusPulling:
			sb.Status, sb.Error = models.StatusError, "cold restore interrupted by gateway restart"
			s.persist(ctx, sb, "reconcile: persist interrupted restore")
		}
		return
	}
	// A timed-out create may become visible after the first negative
	// observation. Check its generation again, without replaying the request.
	if sb.Status == models.StatusCreating || sb.Status == models.StatusPulling || sb.Status == models.StatusError {
		if pendingReinstall(sb) && !s.recoverReplacement(ctx, sb) {
			return
		}
	}
	var st driver.Status
	if probe, ok := s.drv.(interface {
		TryStatus(context.Context, string) (driver.Status, bool, error)
	}); ok {
		var checked bool
		st, checked, err = probe.TryStatus(ctx, id)
		if !checked && err == nil {
			return
		}
	} else {
		st, err = s.drv.Status(ctx, id)
	}
	if sb.Status == models.StatusCreating || sb.Status == models.StatusPulling {
		attempt := &provisioningAttempt{recovery: sb}
		s.provisioning.Store(id, attempt)
		if s.store.C != nil {
			// Every replica uses the persisted start time. Only this guarded probe
			// can advance the record, with no detached per-replica status pollers.
			defer s.finishProvisioning(id, attempt)
			if err != nil {
				// Even an overdue attempt needs a successful observation.
				// An unavailable provider gives no evidence of a timeout.
				log.Warn().Err(err).Str("sandbox_id", id).Msg("recovery probe deferred")
				return
			}
			s.observeRecovery(ctx, attempt, st, time.Since(sb.UpdatedAt) >= s.cfg.FinalizeTimeout)
		} else if err != nil || !s.observeRecovery(ctx, attempt, st, false) {
			s.workers.Go(func() { s.pollRecovery(attempt, err != nil) })
		}
		return
	}
	if err != nil {
		if ctx.Err() != nil {
			s.deferProbe(id)
		}
		log.Warn().Err(err).Str("sandbox_id", sb.ID).Msg("reconcile: driver status failed")
		return
	}
	s.syncObservedStatus(ctx, sb, st, true)
}

// mergeEnv overlays extra onto a copy of base (extra wins). Nil-safe.
func mergeEnv(base, extra map[string]string) map[string]string {
	out := maps.Clone(base)
	if out == nil {
		out = make(map[string]string, len(extra))
	}
	maps.Copy(out, extra)
	return out
}
