package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/logging"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/store"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// destroyDriverTimeout bounds best-effort workload teardown on DELETE.
const destroyDriverTimeout = 2 * time.Minute

// ErrEndpointNotFound is returned by Host when the sandbox exists but the
// requested port is not exposed. Handlers map it to 404 (not 500).
var ErrEndpointNotFound = errors.New("no endpoint for port")

// ErrLogsUnsupported is returned when the configured driver cannot retrieve
// container logs. Handlers map it to 501. Docker and kubernetes implement Logs;
// the mapping remains for any driver that still returns driver.ErrLogsUnsupported.
var ErrLogsUnsupported = driver.ErrLogsUnsupported

// lbWaiter is optionally implemented by drivers that expose LoadBalancer-backed
// endpoints (kubernetes + MetalLB). The service waits for the IP before probing.
type lbWaiter interface {
	WaitLoadBalancerIP(ctx context.Context, id string, timeout time.Duration) (string, error)
}

// Config tunes the service orchestration.
type Config struct {
	Pool          Pool
	Image         string
	Ports         []int // public ports to publish (gateway ports.Public())
	InternalPorts []int // cdp/novnc — cluster/container network only
	SessionPort   int   // port used for the readiness probe (default 8765)
	WorkspaceDir  string
	// FinalizeTimeout bounds async readiness (LB IP + session probe).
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
	drv   driver.Driver
	store *store.Store
	cfg   Config

	// imagePullMu + imagePullWait dedupe concurrent pulls of the same image
	// so multiple Creates share one docker pull (plan g2.2 / f9).
	imagePullMu    sync.Mutex
	imagePullWait  map[string]*imagePullFlight
	lifecycleLocks sync.Map
	// Process-local attempts distinguish an active async handoff from a
	// creating record left behind by an earlier crashed gateway process.
	provisioning sync.Map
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
	if cfg.SessionPort == 0 {
		cfg.SessionPort = 8765
	}
	if cfg.FinalizeTimeout == 0 {
		cfg.FinalizeTimeout = 5 * time.Minute
	}
	return &SandboxService{
		drv:           drv,
		store:         st,
		cfg:           cfg,
		imagePullWait: map[string]*imagePullFlight{},
	}
}

// CreateRequest is the caller-supplied sandbox creation input.
type CreateRequest struct {
	Env          map[string]string
	Labels       map[string]string
	WorkspaceDir string
	Ports        []int // extra ports to expose in addition to image defaults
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
func (s *SandboxService) Create(_ context.Context, req CreateRequest) (*models.Sandbox, error) {
	image := req.Image
	if image == "" {
		image = s.cfg.Image
	}
	cpu, mem, disk, err := s.cfg.Resources.Resolve(image, req.CPUCores, req.MemoryMB, req.DiskGi)
	if err != nil {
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
	ports := subtractPorts(mergePorts(s.cfg.Ports, req.Ports), s.cfg.InternalPorts)

	sb := &models.Sandbox{
		ID:       id,
		Name:     id,
		Status:   models.StatusCreating,
		Image:    image,
		CPUCores: cpu,
		MemoryMB: mem,
		DiskGi:   disk,
	}
	// Persist config injection as env (SANDBOX_INJECT) on the record so it is
	// durable: Reinstall/reconcile rebuild the workload from stored env, and a
	// pod recreate must re-seed the same config. Without this, injection would
	// only survive the very first pod (Config lives in-memory on the request).
	env := mergeEnv(req.Env, configInjectEnv(req.Config))
	if env == nil {
		env = map[string]string{}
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
	sb.SetEnv(env)
	sb.SetLabels(req.Labels)
	spec := driver.Spec{
		ID: id, Image: image, Env: env, Ports: ports, InternalPorts: s.cfg.InternalPorts,
		WorkspaceDir: workspace, Mounts: req.Mounts, Config: req.Config, Labels: req.Labels,
		Resources: driver.Resources{CPUCores: cpu, MemoryMB: mem, DiskGi: disk},
	}
	if s.cfg.Pool.ID != "" {
		spec.Runtime = true
		spec.Ports = nil
		spec.InternalPorts = nil
	}
	if err := saveSpec(sb, spec); err != nil {
		return nil, err
	}
	persistCtx, persistCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer persistCancel()
	log.Info().Str("sandbox_id", id).Msg("persist creating record")
	attempt := s.beginProvisioning(id)
	if err := s.store.Create(persistCtx, sb); err != nil {
		s.finishProvisioning(id, attempt)
		log.Error().Err(err).Str("sandbox_id", id).Msg("persist creating record failed")
		return nil, fmt.Errorf("persist creating record: %w", err)
	}
	log.Info().Str("sandbox_id", id).Msg("persist creating record ok")

	// Detach from the request context so ingress/client cancel cannot leave a
	// half-applied Deployment/PVC without a matching store error flip.
	go func() {
		unlock := s.lockLifecycle(id)
		defer unlock()
		defer s.finishProvisioning(id, attempt)
		if !s.ownsProvisioning(id, attempt) {
			return
		}
		if current, err := s.store.Get(context.Background(), id); err != nil || current.Status != models.StatusCreating {
			return
		}
		bg, cancel := context.WithTimeout(context.Background(), s.cfg.FinalizeTimeout)
		defer cancel()
		log.Info().
			Str("sandbox_id", id).
			Str("image", image).
			Float64("cpu_cores", cpu).
			Int64("memory_mb", mem).
			Int64("disk_gi", disk).
			Msg("sandbox provision starting")
		if err := s.ensureImageBeforeCreate(bg, id, image); err != nil {
			s.fail(id, fmt.Sprintf("pull image: %v", err))
			return
		}
		h, err := s.drv.Create(bg, spec)
		if err != nil {
			s.fail(id, fmt.Sprintf("create: %v", err))
			return
		}
		cur, getErr := s.store.Get(context.Background(), id)
		if getErr != nil {
			log.Error().Err(getErr).Str("sandbox_id", id).Msg("create: reload after provision failed")
			return
		}
		cur.Name = h.Name
		cur.Namespace = h.Namespace
		if len(h.Endpoints) > 0 {
			cur.SetEndpoints(h.Endpoints)
		}
		s.persist(cur, "persist create provisional status")
		s.finalize(id)
	}()

	return sb, nil
}

// ensureImageBeforeCreate pulls the runtime image when missing. Sets store
// status to pulling for the duration so GET /sandboxes/:id reports a distinct
// phase. Concurrent Creates for the same image share one pull.
func (s *SandboxService) ensureImageBeforeCreate(ctx context.Context, sandboxID, image string) error {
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

	s.setStatus(sandboxID, models.StatusPulling, "")
	log.Info().Str("sandbox_id", sandboxID).Str("image", image).Msg("sandbox image pull starting")
	if err := s.pullImageOnce(ctx, image, ensurer); err != nil {
		return err
	}
	s.setStatus(sandboxID, models.StatusCreating, "")
	log.Info().Str("sandbox_id", sandboxID).Str("image", image).Msg("sandbox image pull ok")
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

func (s *SandboxService) setStatus(id, status, errMsg string) {
	sb, err := s.store.Get(context.Background(), id)
	if err != nil {
		log.Error().Err(err).Str("sandbox_id", id).Str("status", status).Msg("setStatus: load failed")
		return
	}
	sb.Status = status
	sb.Error = errMsg
	s.persist(sb, "persist "+status+" status")
}

// finalize waits for the sandbox to become reachable and backfills endpoints.
func (s *SandboxService) finalize(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), s.cfg.FinalizeTimeout)
	defer cancel()

	if s.cfg.Pool.ID != "" {
		s.finalizeRuntime(ctx, id)
		return
	}
	// For LB-backed drivers, wait for the external IP first.
	if w, ok := s.drv.(lbWaiter); ok {
		if _, err := w.WaitLoadBalancerIP(ctx, id, s.cfg.FinalizeTimeout); err != nil {
			s.fail(id, fmt.Sprintf("wait loadbalancer ip: %v", err))
			return
		}
	}

	eps, err := s.drv.Endpoints(ctx, id)
	if err != nil {
		s.fail(id, fmt.Sprintf("resolve endpoints: %v", err))
		return
	}
	addr := eps[s.cfg.SessionPort]
	if addr == "" {
		s.fail(id, fmt.Sprintf("no endpoint for session port %d", s.cfg.SessionPort))
		return
	}
	if err := waitTCP(ctx, addr); err != nil {
		s.fail(id, fmt.Sprintf("session port not ready: %v", err))
		return
	}

	sb, err := s.store.Get(context.Background(), id)
	if err != nil {
		log.Error().Err(err).Str("sandbox_id", id).Msg("finalize: load sandbox failed")
		return
	}
	sb.SetEndpoints(eps)
	sb.Status = models.StatusRunning
	sb.Error = ""
	s.persist(sb, "persist running status")
	log.Info().
		Str("sandbox_id", id).
		Interface("endpoints", eps).
		Msg("sandbox ready")
}

func (s *SandboxService) fail(id, msg string) {
	sb, err := s.store.Get(context.Background(), id)
	if err != nil {
		log.Error().Err(err).Str("sandbox_id", id).Str("fail_reason", msg).Msg("fail: load sandbox failed")
		return
	}
	sb.Status = models.StatusError
	sb.Error = msg
	s.persist(sb, "persist error status")
	log.Error().Str("sandbox_id", id).Str("err", msg).Msg("sandbox failed")
}

// persist writes sb and records any store error (logging-spec: never silence failures).
func (s *SandboxService) persist(sb *models.Sandbox, msg string) {
	logging.SaveErr(s.store.Save(context.Background(), sb), msg, map[string]any{"sandbox_id": sb.ID, "status": sb.Status})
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

// Reinstall rebuilds the sandbox workload. preserveData keeps the data PVC
// (kubernetes) / anonymous volumes (docker); workspace wipe deletes them.
// Host-mounted shared config (ConfigInject.HostPath / .cursor) is never removed.
func (s *SandboxService) Reinstall(ctx context.Context, id string, preserveData bool) error {
	unlock := s.lockLifecycle(id)
	defer unlock()
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if sb.Status == models.StatusDeleting || sb.Status == models.StatusStopping || sb.WorkloadReleased {
		return fmt.Errorf("restore the sandbox before reinstalling")
	}
	if _, active := s.provisioning.Load(id); active {
		return fmt.Errorf("sandbox provisioning is in progress")
	}
	spec, err := s.specForStart(sb)
	if err != nil {
		return err
	}
	if spec.Runtime {
		if err := s.cfg.Pool.attach(id, spec.Env, spec.Labels); err != nil {
			return err
		}
		sb.SetEnv(spec.Env)
	}
	sb.Status, sb.Error = models.StatusCreating, ""
	attempt := s.beginProvisioning(id)
	if err := s.store.Save(ctx, sb); err != nil {
		s.finishProvisioning(id, attempt)
		return err
	}
	go func() {
		unlock := s.lockLifecycle(id)
		defer unlock()
		defer s.finishProvisioning(id, attempt)
		if !s.ownsProvisioning(id, attempt) {
			return
		}
		bg, cancel := context.WithTimeout(context.Background(), s.cfg.FinalizeTimeout)
		defer cancel()
		current, err := s.store.Get(bg, id)
		if err != nil || current.Status != models.StatusCreating {
			return
		}
		if err := s.ensureImageBeforeCreate(bg, id, spec.Image); err != nil {
			s.fail(id, fmt.Sprintf("pull image: %v", err))
			return
		}
		if err := s.drv.Reinstall(bg, spec, preserveData); err != nil {
			s.fail(id, fmt.Sprintf("reinstall: %v", err))
			return
		}
		s.finalize(id)
	}()
	return nil
}

// Status returns the live driver status of a sandbox.
func (s *SandboxService) Status(ctx context.Context, id string) (driver.Status, error) {
	sb, err := s.store.Get(context.Background(), id)
	if err != nil {
		return "", err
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
	if a, ok := attempt.(*provisioningAttempt); ok && a.recovery != nil {
		s.observeRecovery(a, st, false)
	} else {
		s.syncObservedStatus(sb, st)
	}
	return st, nil
}

// syncObservedStatus records lifecycle changes the provider made on its own,
// such as an expiry pause or kill, so List stops reporting a stale running.
// Creating and pulling records belong to finalize and are left alone, and the
// update applies only if no lifecycle call changed or deleted the record since.
func (s *SandboxService) syncObservedStatus(sb *models.Sandbox, st driver.Status) {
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
	changed, err := s.store.TransitionStatus(context.Background(), sb.ID, sb.Status, next, reason)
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

// Host returns the client-reachable address for a single port.
func (s *SandboxService) Host(ctx context.Context, id string, port int) (string, error) {
	sb, err := s.store.Get(context.Background(), id)
	if err != nil {
		return "", err
	}
	if addr := sb.Endpoints()[port]; addr != "" {
		return addr, nil
	}
	eps, err := s.drv.Endpoints(ctx, id)
	if err != nil {
		return "", err
	}
	addr := eps[port]
	if addr == "" {
		return "", fmt.Errorf("%w %d", ErrEndpointNotFound, port)
	}
	return addr, nil
}

// portPublisher is implemented by drivers that can add a public port after create (kubernetes).
type portPublisher interface {
	PublishPort(ctx context.Context, id string, port int) error
}

// PublishPort ensures port is on the sandbox publish surface and returns its address.
// Docker cannot add -p after create; missing ports stay ErrEndpointNotFound.
func (s *SandboxService) PublishPort(ctx context.Context, id string, port int) (string, error) {
	unlock := s.lockLifecycle(id)
	defer unlock()
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if sb.Status == models.StatusDeleting || sb.Status == models.StatusStopping || sb.WorkloadReleased {
		return "", fmt.Errorf("sandbox is unavailable")
	}
	spec, err := loadSpec(sb)
	if err != nil {
		return "", err
	}
	if port < 1 || port > 65535 || slices.Contains(spec.InternalPorts, port) || slices.Contains(s.cfg.InternalPorts, port) {
		return "", fmt.Errorf("%w %d", ErrEndpointNotFound, port)
	}

	// A previous attempt may have published the port but failed to commit
	// its record. Only the provider can confirm the current mapping.
	eps, err := s.drv.Endpoints(ctx, id)
	if err != nil {
		return "", err
	}
	addr := strings.TrimSpace(eps[port])
	pub, supported := s.drv.(portPublisher)
	if addr == "" {
		if !supported {
			return "", fmt.Errorf("%w %d", ErrEndpointNotFound, port)
		}
		if err := pub.PublishPort(ctx, id, port); err != nil {
			return "", err
		}
	} else if !supported || (slices.Contains(spec.Ports, port) && sb.Endpoints()[port] == addr) {
		return addr, nil
	}

	// Publication has already taken effect. Persist the new port even if
	// the requesting client disconnects before receiving its address.
	writeCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if addr == "" {
		eps, err = s.drv.Endpoints(writeCtx, id)
		if err != nil {
			return "", err
		}
		addr = strings.TrimSpace(eps[port])
		if addr == "" {
			return "", fmt.Errorf("%w %d", ErrEndpointNotFound, port)
		}
	}
	sb, err = s.store.Get(writeCtx, id)
	if err != nil {
		return "", err
	}
	merged := sb.Endpoints()
	merged[port] = addr
	sb.SetEndpoints(merged)
	spec.Ports = driver.AppendPort(spec.Ports, port)
	if err := saveSpec(sb, spec); err != nil {
		return "", err
	}
	if err := s.store.Save(writeCtx, sb); err != nil {
		return "", err
	}
	return addr, nil
}

// SweepOrphans destroys driver workloads that have no matching store record.
// Workloads younger than OrphanGCMinAge (when set and CreatedAt is known) are
// skipped to avoid racing create/read-replica lag.
func (s *SandboxService) SweepOrphans(ctx context.Context) (int, error) {
	live, err := s.drv.List(ctx)
	if err != nil {
		return 0, fmt.Errorf("list driver workloads: %w", err)
	}
	records, err := s.store.List(ctx, ListFilter{})
	if err != nil {
		return 0, fmt.Errorf("list store records: %w", err)
	}
	known := make(map[string]struct{}, len(records))
	for i := range records {
		known[records[i].ID] = struct{}{}
	}

	removed := 0
	for _, h := range live {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		if h == nil || h.ID == "" {
			continue
		}
		if _, ok := known[h.ID]; ok {
			continue
		}
		if s.cfg.OrphanGCMinAge > 0 && !h.CreatedAt.IsZero() && time.Since(h.CreatedAt) < s.cfg.OrphanGCMinAge {
			log.Debug().
				Str("sandbox_id", h.ID).
				Str("name", h.Name).
				Dur("age", time.Since(h.CreatedAt)).
				Msg("orphan gc: skip young workload")
			continue
		}
		// A record may have appeared since the inventory query. Only a confirmed
		// not-found authorizes deletion; database failures stop the sweep.
		if _, err := s.store.Get(ctx, h.ID); err == nil {
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			return removed, fmt.Errorf("recheck orphan %s: %w", h.ID, err)
		}
		log.Info().
			Str("sandbox_id", h.ID).
			Str("name", h.Name).
			Str("driver", s.drv.Name()).
			Msg("orphan gc: destroying workload with no store record")
		bg, cancel := context.WithTimeout(ctx, destroyDriverTimeout)
		err := s.drv.Destroy(bg, h.ID)
		cancel()
		if err != nil {
			log.Warn().Err(err).Str("sandbox_id", h.ID).Msg("orphan gc: destroy failed")
			continue
		}
		removed++
	}
	return removed, nil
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
		s.retryDeletes(ctx)
		c, cancel := context.WithTimeout(ctx, destroyDriverTimeout+30*time.Second)
		defer cancel()
		n, err := s.SweepOrphans(c)
		if err != nil {
			log.Error().Err(err).Msg("orphan gc sweep failed")
			return
		}
		log.Info().Int("removed", n).Msg("orphan gc sweep complete")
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

// publishConverger is optionally implemented by drivers that can heal the
// external publish surface (kubernetes LB/ClusterIP) without a full Spec.
// Docker does not implement it: already-running -p mappings are not rewritten.
type publishConverger interface {
	ConvergePublishSurface(ctx context.Context, id string) error
}

func (s *SandboxService) convergePublishSurface(ctx context.Context, id string) {
	c, ok := s.drv.(publishConverger)
	if !ok {
		return
	}
	if err := c.ConvergePublishSurface(ctx, id); err != nil {
		log.Warn().Err(err).Str("sandbox_id", id).Msg("reconcile: converge publish surface failed")
	}
}

// ReconcileOnStartup reconciles persisted records against live driver state
// after a gateway restart: it refreshes statuses/endpoints and marks records
// whose resources vanished as error. For kubernetes it also converges Service
// ports so inventory LoadBalancers drop unauthenticated 9222/6080.
func (s *SandboxService) ReconcileOnStartup(ctx context.Context) {
	records, err := s.store.List(context.Background(), ListFilter{})
	if err != nil {
		log.Error().Err(err).Msg("reconcile: list records failed")
		return
	}
	for _, row := range records {
		if row.Status == models.StatusDeleting {
			if err := s.Destroy(ctx, row.ID); err != nil {
				log.Warn().Err(err).Str("sandbox_id", row.ID).Msg("retry sandbox cleanup")
			}
			continue
		}
		s.reconcileOne(ctx, row.ID)
	}
	log.Info().Int("count", len(records)).Msg("reconcile complete")
}

func (s *SandboxService) reconcileOne(ctx context.Context, id string) {
	// A slow provision already owns reconciliation for this process. Do not
	// make startup recovery wait behind its readiness/network operations.
	if _, active := s.provisioning.Load(id); active {
		return
	}
	unlock := s.lockLifecycle(id)
	defer unlock()
	if _, active := s.provisioning.Load(id); active {
		return
	}
	sb, err := s.store.Get(ctx, id)
	if err != nil {
		return
	}
	// Only the lifecycle operation itself can confirm save/delete completion.
	if sb.Status == models.StatusDeleting || sb.Status == models.StatusStopping {
		return
	}
	if sb.WorkloadReleased {
		if sb.Status == models.StatusCreating || sb.Status == models.StatusPulling {
			sb.Status, sb.Error = models.StatusError, "cold restore interrupted by gateway restart"
			s.persist(sb, "reconcile: persist interrupted restore")
		}
		return
	}
	st, err := s.drv.Status(ctx, sb.ID)
	if s.cfg.Pool.ID != "" && (sb.Status == models.StatusCreating || sb.Status == models.StatusPulling) {
		attempt := &provisioningAttempt{recovery: sb}
		s.provisioning.Store(id, attempt)
		if err != nil || !s.observeRecovery(attempt, st, false) {
			go s.pollRecovery(attempt)
		}
		return
	}
	if err != nil {
		log.Warn().Err(err).Str("sandbox_id", sb.ID).Msg("reconcile: driver status failed")
		return
	}
	if s.cfg.Pool.ID != "" {
		s.syncObservedStatus(sb, st)
		return
	}
	switch st {
	case driver.StatusNotFound:
		if sb.Status != models.StatusError {
			sb.Status = models.StatusError
			sb.Error = "resource not found on reconcile"
			s.persist(sb, "reconcile: persist not-found status")
		}
	case driver.StatusRunning:
		s.convergePublishSurface(ctx, sb.ID)
		eps, epErr := s.drv.Endpoints(ctx, sb.ID)
		if epErr != nil {
			logging.WarnErr(epErr, "reconcile: endpoints failed", map[string]any{"sandbox_id": sb.ID})
		} else if len(eps) > 0 {
			sb.SetEndpoints(eps)
		}
		sb.Status = models.StatusRunning
		s.persist(sb, "reconcile: persist running status")
	case driver.StatusStopped:
		// Scale=0 keeps Services; still drop 9222/6080 from inventory LBs.
		s.convergePublishSurface(ctx, sb.ID)
		sb.Status = models.StatusStopped
		s.persist(sb, "reconcile: persist stopped status")
	case driver.StatusPending:
		s.convergePublishSurface(ctx, sb.ID)
	}
}

// configInjectEnv translates a URL config bundle into the SANDBOX_INJECT env
// contract understood by the image's startup.sh. HostPath (docker same-host
// bind-mount) cannot be expressed as env and is handled by the driver via
// Spec.Config at create time; only the URL path is persisted here so it survives
// reinstall/reconcile.
func configInjectEnv(cfg *driver.ConfigInject) map[string]string {
	if cfg == nil || cfg.BundleURL == "" {
		return nil
	}
	inject := cfg.BundleURL
	if cfg.ConfigRoot != "" {
		inject += "|" + cfg.ConfigRoot
	}
	out := map[string]string{"SANDBOX_INJECT": inject}
	if cfg.Headers != "" {
		out["SANDBOX_INJECT_HEADERS"] = cfg.Headers
	}
	return out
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

func mergePorts(base, extra []int) []int {
	seen := map[int]struct{}{}
	var out []int
	for _, p := range append(append([]int{}, base...), extra...) {
		if p <= 0 {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

func subtractPorts(ports, remove []int) []int {
	if len(remove) == 0 || len(ports) == 0 {
		return ports
	}
	drop := map[int]struct{}{}
	for _, p := range remove {
		if p > 0 {
			drop[p] = struct{}{}
		}
	}
	var out []int
	for _, p := range ports {
		if _, ok := drop[p]; ok {
			continue
		}
		out = append(out, p)
	}
	return out
}

func waitTCP(ctx context.Context, addr string) error {
	dialer := net.Dialer{Timeout: 3 * time.Second}
	for {
		conn, err := dialer.DialContext(ctx, "tcp", addr)
		if err == nil {
			logging.WarnErr(conn.Close(), "waitTCP: close probe conn", map[string]any{"addr": addr})
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}
