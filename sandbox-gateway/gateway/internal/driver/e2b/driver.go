package e2b

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"maps"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"sandbox-gateway/internal/cluster"
	"sandbox-gateway/internal/driver"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

const ownerLabel = "grasp.gateway.owner"
const idLabel = "grasp.gateway.id"
const driverLabel = "grasp.gateway.driver"
const reinstallLabel = "grasp.gateway.reinstall"

// TemplateProfile is an immutable, prepared E2B template. DiskGi is the
// minimum initial available workspace capacity, not a dynamically sized PVC.
type TemplateProfile struct {
	Image      string  `json:"image" yaml:"image"`
	TemplateID string  `json:"templateID" yaml:"templateID"`
	CPUCores   float64 `json:"cpuCores" yaml:"cpuCores"`
	MemoryMB   int64   `json:"memoryMB" yaml:"memoryMB"`
	DiskGi     int64   `json:"diskGi" yaml:"diskGi"`
}

type Options struct {
	ClientOptions
	OwnerID       string
	Cluster       *cluster.Cluster
	Profiles      []TemplateProfile
	BootTimeout   time.Duration
	Lease         time.Duration
	RenewInterval time.Duration
	AutoPause     bool
}

type Driver struct {
	lifetime context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	opts     Options
	client   *Client
	mu       sync.Mutex
	entries  map[string]*entry
}

const resumeConnectAttempts = 3

var resumeConnectBackoff = 250 * time.Millisecond

// connectForResume tolerates a provider returning a transient 5xx while a
// paused Embed guest is becoming reachable again. A connect request only
// resumes the existing provider ID; retrying it cannot create another guest.
// Cancellation and 4xx responses remain fail-fast so credentials, ownership
// and caller cancellation errors are not hidden. A transport failure can be
// transient while Embed reconnects its private control route, so it receives
// the same bounded retry as a provider 5xx.
func (d *Driver) connectForResume(ctx context.Context, providerID string) (*Sandbox, error) {
	for attempt := 0; attempt < resumeConnectAttempts; attempt++ {
		s, err := d.client.Connect(ctx, providerID, int(d.opts.Lease/time.Second))
		if err == nil {
			return s, nil
		}
		var apiErr *APIError
		retry := true
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, driver.ErrPausePending) {
			retry = false
		} else if errors.As(err, &apiErr) {
			retry = apiErr.HTTPStatus >= http.StatusInternalServerError && apiErr.HTTPStatus <= 599
		}
		if !retry || attempt+1 >= resumeConnectAttempts {
			return nil, err
		}
		delay := resumeConnectBackoff * time.Duration(1<<attempt)
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return nil, ctx.Err()
		}
	}
	return nil, errors.New("E2B resume connect attempts exhausted")
}

func New(opts Options) (*Shared, error) {
	s, err := NewUnstarted(opts)
	if err != nil {
		return nil, err
	}
	s.StartMaintenance()
	return s, nil
}

// NewUnstarted validates the provider without touching any guests. The
// server verifies the pool and target before starting background work.
func NewUnstarted(opts Options) (*Shared, error) {
	if !providerIDPattern.MatchString(opts.OwnerID) || opts.Cluster == nil || len(opts.Profiles) == 0 {
		return nil, errors.New("E2B requires a stable ownerID, shared journal and prepared template profiles")
	}
	for i, p := range opts.Profiles {
		if p.Image == "" || !validTemplateRef(p.TemplateID) || p.CPUCores <= 0 || math.IsInf(p.CPUCores, 0) || math.Trunc(p.CPUCores) != p.CPUCores || p.MemoryMB <= 0 || p.DiskGi <= 0 || p.DiskGi > 1<<30 {
			return nil, errors.New("invalid E2B prepared template profile")
		}
		for _, q := range opts.Profiles[:i] {
			if p.Image == q.Image && p.CPUCores == q.CPUCores && p.MemoryMB == q.MemoryMB && p.DiskGi == q.DiskGi {
				return nil, errors.New("duplicate E2B template profile")
			}
		}
	}
	if opts.BootTimeout <= 0 {
		opts.BootTimeout = 5 * time.Minute
	}
	if opts.Lease <= 0 {
		opts.Lease = time.Hour
	}
	if opts.RenewInterval <= 0 {
		opts.RenewInterval = opts.Lease / 3
	}
	if opts.Lease < 30*time.Second || opts.RenewInterval >= opts.Lease/2 {
		return nil, errors.New("E2B renewal must leave at least half the lease for retries")
	}
	c, err := NewClient(opts.ClientOptions)
	if err != nil {
		return nil, err
	}
	return &Shared{opts: opts, client: c}, nil
}
func (*Driver) Name() string { return "e2b" }

func (d *Driver) owns(s *Sandbox, id string) bool {
	return s.Metadata[ownerLabel] == d.opts.OwnerID && s.Metadata[idLabel] == id && s.Metadata[driverLabel] == "e2b"
}
func (d *Driver) lookup(id string) (*entry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.entries[id]
	if e == nil {
		return nil, ErrNotFound
	}
	return e, nil
}

// currentEntry is called with e.mu held. A lookup or maintenance snapshot can
// outlive a destroy/reinstall, so acquiring the old entry's lock alone does not
// authorize touching the replacement's journal or provider resources.
func (d *Driver) currentEntry(e *entry) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.entries[e.record.ID] == e
}

func (d *Driver) lockEntry(id string) (*entry, error) {
	e, err := d.lookup(id)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if !d.currentEntry(e) {
		e.mu.Unlock()
		return nil, ErrNotFound
	}
	return e, nil
}
func (o Options) profile(spec driver.Spec) (TemplateProfile, error) {
	for _, p := range o.Profiles {
		if p.Image == spec.Image && p.CPUCores == spec.Resources.CPUCores && p.MemoryMB == spec.Resources.MemoryMB && p.DiskGi == spec.Resources.DiskGi {
			return p, nil
		}
	}
	return TemplateProfile{}, errors.New("no prepared E2B template matches image, CPU, memory and initial disk capacity")
}

func (d *Driver) Create(parent context.Context, spec driver.Spec) (result *driver.Handle, err error) {
	if !providerIDPattern.MatchString(spec.ID) {
		return nil, errors.New("invalid E2B gateway sandbox ID")
	}
	p, err := d.opts.profile(spec)
	if err != nil {
		return nil, err
	}
	if len(spec.Mounts) > 0 || spec.Config != nil && spec.Config.HostPath != "" {
		return nil, errors.New("E2B cannot mount gateway host paths; use bundle injection")
	}
	a := runnerFor(spec)
	env, err := launchEnvironment(spec, a)
	if err != nil {
		return nil, err
	}
	envText, err := shellEnvironment(env)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(parent, d.opts.BootTimeout)
	defer cancel()
	e := &entry{record: record{
		ID: spec.ID, Profile: p, Phase: "creating", CreatedAt: time.Now().UTC(),
		WorkspaceDir: spec.WorkspaceDir, RunnerBinding: a.Binding(),
	}, cancel: cancel}
	for _, v := range env {
		if v != "" {
			e.record.Secrets = append(e.record.Secrets, v)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	d.mu.Lock()
	if d.entries[spec.ID] != nil {
		d.mu.Unlock()
		return nil, errors.New("E2B gateway sandbox already exists")
	}
	d.entries[spec.ID] = e
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		e.cancel = nil
		d.mu.Unlock()
		if err != nil && d.currentEntry(e) {
			e.record.IncompleteCreate = true
			e.record.Phase = "deleting"
			_ = d.save(&e.record)
			cleanupCtx, cleanupCancel := context.WithTimeout(d.journalContext(), 30*time.Second)
			defer cleanupCancel()
			_ = d.cleanup(cleanupCtx, e)
		}
	}()
	if err = d.save(&e.record); err != nil {
		return nil, err
	}
	metadata := map[string]string{}
	for k, v := range spec.Labels {
		metadata[k] = v
	}
	metadata[ownerLabel] = d.opts.OwnerID
	metadata[idLabel] = spec.ID
	metadata[driverLabel] = "e2b"
	delete(metadata, reinstallLabel)
	if spec.ReinstallID != "" {
		metadata[reinstallLabel] = spec.ReinstallID
	}
	e.record.UncertainUntil = time.Now().Add(d.opts.Lease + time.Minute)
	if err = d.save(&e.record); err != nil {
		return nil, err
	}
	s, createErr := d.client.Create(ctx, CreateOptions{TemplateID: p.TemplateID, TimeoutSeconds: int(d.opts.Lease / time.Second), AutoPause: d.opts.AutoPause, EnvVars: env, Metadata: metadata})
	if s != nil {
		e.record.UncertainUntil = time.Time{}
		e.record.Provider = *s
		e.record.Provider.Metadata = metadata
		if saveErr := d.save(&e.record); saveErr != nil {
			return nil, saveErr
		}
	}
	if createErr != nil {
		var apiErr *APIError
		if errors.As(createErr, &apiErr) && apiErr.HTTPStatus >= 400 && apiErr.HTTPStatus < 500 {
			e.record.UncertainUntil = time.Time{}
		}
		return nil, createErr
	}
	if s == nil {
		return nil, errors.New("E2B create returned no sandbox")
	}
	actual, getErr := d.client.Get(ctx, s.ID)
	if getErr != nil {
		return nil, getErr
	}
	if !d.matchesMachine(&e.record, actual) || actual.TemplateID != s.TemplateID {
		return nil, errors.New("E2B provider template resources or ownership differ from requested profile")
	}
	if err = d.provision(ctx, &e.record, envText, a); err != nil {
		return nil, err
	}
	e.record.Phase = "running"
	if err = d.save(&e.record); err != nil {
		return nil, err
	}
	return handle(&e.record, driver.StatusRunning), nil
}

func launchEnvironment(spec driver.Spec, a link.Agent) (map[string]string, error) {
	env := maps.Clone(spec.Env)
	if env == nil {
		env = map[string]string{}
	}
	// The guest uses its VM filesystem. Never forward a container launch
	// hint from the project's environment.
	delete(env, link.TmpfsWorkspaceEnv)
	if a.Key != "" {
		if a.Binding() == "" || a.Instance != spec.ID || spec.WorkspaceDir == "" {
			return nil, errors.New("invalid E2B Runner launch")
		}
		env[link.IdentityFileEnv] = runnerFile
	}
	env["WORKSPACE_DIR"] = spec.WorkspaceDir
	if env["PATH"] == "" {
		env["PATH"] = "/root/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/usr/local/go/bin:/root/go/bin"
	}
	if env["PLAYWRIGHT_BROWSERS_PATH"] == "" {
		env["PLAYWRIGHT_BROWSERS_PATH"] = "/ms-playwright"
	}
	if spec.Config != nil && spec.Config.ConfigRoot != "" {
		env["CONFIG_ROOT"] = spec.Config.ConfigRoot
	}
	if env["GRASP_RUNTIME_URL"] == "" {
		return nil, errors.New("E2B requires GRASP_RUNTIME_URL")
	}
	return env, nil
}

func shellEnvironment(env map[string]string) (string, error) {
	keys := make([]string, 0, len(env))
	for k, v := range env {
		if !validEnvKey(k) || strings.ContainsRune(v, 0) {
			return "", errors.New("invalid E2B environment variable")
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out strings.Builder
	for _, k := range keys {
		out.WriteString("export " + k + "=" + shellQuote(env[k]) + "\n")
	}
	return out.String(), nil
}
func validEnvKey(k string) bool {
	if k == "" {
		return false
	}
	for i, c := range k {
		if !(c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }

func (d *Driver) provision(ctx context.Context, r *record, environment string, a link.Agent) error {
	root := bootstrapRoot
	// envd writes inherit its umask. Create a root-only parent before uploading
	// any credential, instead of staging readable files in /tmp.
	if err := d.prepareWorkspace(ctx, r, r.WorkspaceDir); err != nil {
		return err
	}
	if a.Key != "" {
		if err := d.client.WriteFile(ctx, &r.Provider, runnerFile, []byte(runnerIdentity(a))); err != nil {
			return err
		}
	}
	bootstrap := "#!/bin/bash\nset -u\nsource /run/grasp-e2b/env.sh\nexport GRASP_SERVICES_LOG=/run/grasp-e2b/bootstrap.log\nmkdir -p -- \"$WORKSPACE_DIR\"\n/grasp-bootstrap.sh fetch\ncode=$?\nprintf '%s' \"$code\" > /run/grasp-e2b/bootstrap.exit\nexit \"$code\"\n"
	files := map[string][]byte{"env.sh": []byte(environment), "bootstrap.sh": []byte(bootstrap)}
	for _, name := range []string{"env.sh", "bootstrap.sh"} {
		if err := d.client.WriteFile(ctx, &r.Provider, root+"/"+name, files[name]); err != nil {
			return err
		}
	}
	command := "umask 077; chmod 600 /run/grasp-e2b/*; nohup bash /run/grasp-e2b/bootstrap.sh >/run/grasp-e2b/bootstrap.log 2>&1 </dev/null & wait"
	_, err := d.client.StartDetached(ctx, &r.Provider, command)
	return err
}

func validTemplateRef(value string) bool {
	if value == "" || len(value) > 256 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_-/.:", c)) {
			return false
		}
	}
	return true
}
func (d *Driver) refresh(ctx context.Context, r *record) (*driver.Handle, error) {
	before := r.Phase
	h, err := d.inspect(ctx, r)
	if err == nil && r.Phase != before {
		if err := d.save(r); err != nil {
			return nil, err
		}
	}
	return h, err
}

// inspect updates only the supplied snapshot. Inventory never persists a
// remote observation made after releasing its provider lock.
func (d *Driver) inspect(ctx context.Context, r *record) (*driver.Handle, error) {
	// A live VM is not evidence that the previous owner completed bootstrap.
	// Keep the provider identity for cleanup without promoting the workload.
	if r.IncompleteCreate {
		return handle(r, driver.StatusError), nil
	}
	if r.Restore != nil {
		// An uncertain creation may own compute even when the old guest is gone.
		if !r.Restore.Dispatched {
			return handle(r, driver.StatusStopped), nil
		}
		return handle(r, driver.StatusPending), nil
	}
	s, err := d.client.Get(ctx, r.Provider.ID)
	if errors.Is(err, ErrNotFound) {
		if (r.Phase == "paused" || r.Phase == "releasing") && latestRecoveryPoint(r) != nil {
			return handle(r, driver.StatusStopped), nil
		}
		return handle(r, driver.StatusNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	if !d.knownGuest(r, s) {
		return nil, errors.New("E2B provider ownership or state mismatch")
	}
	if r.Phase == "deleting" || r.Phase == "releasing" {
		status := driver.StatusRunning
		if s.State == "paused" || s.State == "stopped" {
			status = driver.StatusStopped
		}
		return handle(r, status), nil
	}
	if s.State == "paused" || s.State == "stopped" {
		if r.Phase != "paused" {
			r.Phase, r.LatestSnapshotID = "paused", ""
		}
		return handle(r, driver.StatusStopped), nil
	}
	// A Connect reply carries private tokens that GET cannot recover.
	// Seeing running alone must not admit a Runner using the old tokens.
	if r.Phase == "creating" || r.ConnectPending {
		return handle(r, driver.StatusPending), nil
	}
	if r.Phase != "running" {
		r.Phase, r.LatestSnapshotID = "running", ""
	}
	return handle(r, driver.StatusRunning), nil
}

func (d *Driver) Get(ctx context.Context, id string) (*driver.Handle, error) {
	e, err := d.lockEntry(id)
	if err != nil {
		return nil, err
	}
	defer e.mu.Unlock()
	return d.refresh(ctx, &e.record)
}
func (d *Driver) Status(ctx context.Context, id string) (driver.Status, error) {
	e, err := d.lockEntry(id)
	if errors.Is(err, ErrNotFound) {
		return driver.StatusNotFound, nil
	}
	if err != nil {
		return driver.StatusError, err
	}
	defer e.mu.Unlock()
	// Every private preview asset checks sandbox liveness. Bound remote probes
	// to once per two seconds while retaining immediate local lifecycle changes.
	if e.record.Phase == "running" && e.status == driver.StatusRunning && time.Since(e.statusAt) < statusTTL {
		return e.status, nil
	}
	h, err := d.refresh(ctx, &e.record)
	if err != nil {
		return driver.StatusError, err
	}
	e.status, e.statusAt = h.Status, time.Now()
	return h.Status, nil
}

func (d *Driver) Stop(ctx context.Context, id string) error {
	return d.PauseSnapshot(ctx, id, 1)
}

func (d *Driver) PauseSnapshot(ctx context.Context, id string, keep int) error {
	if keep < 1 {
		return errors.New("snapshot retention must be positive")
	}
	e, err := d.lockEntry(id)
	if err != nil {
		return err
	}
	defer e.mu.Unlock()
	r := &e.record
	if r.Phase == "deleting" {
		return ErrNotFound
	}
	if r.Restore != nil {
		return errors.New("E2B snapshot restore is pending")
	}
	// The capture is already committed. Retry release without recapturing the
	// briefly resumed source, which may have advanced beyond the saved state.
	if r.Phase == "releasing" {
		return d.finishSnapshotRelease(ctx, r, keep)
	}
	current, err := d.client.Get(ctx, r.Provider.ID)
	if errors.Is(err, ErrNotFound) && !r.PausePending && r.Phase == "paused" && latestRecoveryPoint(r) != nil {
		r.BackupKeep = keep
		return d.pruneSnapshots(ctx, r, keep)
	}
	if err != nil {
		return err
	}
	if !d.knownGuest(r, current) {
		return errors.New("E2B provider ownership or state mismatch")
	}
	paused := current.State == "paused" || current.State == "stopped"
	if !paused && keep > 1 && !r.PausePending {
		if r.CaptureName == "" {
			var nonce [16]byte
			if _, err := rand.Read(nonce[:]); err != nil {
				return errors.New("cannot allocate E2B snapshot name")
			}
			r.CaptureName = "grasp-" + hex.EncodeToString(nonce[:])
			r.RecoveryPoints = append([]recoveryPoint{{Name: r.CaptureName, SourceID: r.Provider.ID, CreatedAt: time.Now().UTC()}}, r.RecoveryPoints...)
			if err := d.save(r); err != nil {
				return err
			}
		}
		if err := d.captureRecoveryPoint(ctx, r, true); err != nil {
			return err
		}
		for _, p := range r.RecoveryPoints {
			if p.Name == r.CaptureName {
				r.LatestSnapshotID = p.ID
			}
		}
		r.Phase, r.CaptureName, r.BackupKeep = "releasing", "", keep
		if err := d.save(r); err != nil {
			return err
		}
		return d.finishSnapshotRelease(ctx, r, keep)
	}
	// keep1, or an independently paused guest: trust the native snapshot.
	// Do not resume it solely to manufacture historical recovery points.
	// E2B can report "paused" from GET while an accepted capture is still
	// saving. Confirm the same native pause before completing this stop.
	if !paused || r.PausePending {
		err := d.client.Pause(ctx, r.Provider.ID)
		if errors.Is(err, driver.ErrPausePending) && !r.PausePending {
			r.PausePending = true
			if saveErr := d.save(r); saveErr != nil {
				return saveErr
			}
		}
		if err != nil {
			var failure *APIError
			if !r.PausePending || !paused || !errors.As(err, &failure) || !failure.alreadyPaused {
				return err
			}
		}
	}
	r.PausePending, r.ConnectPending = false, false
	r.Phase, r.CaptureName, r.LatestSnapshotID, r.BackupKeep = "paused", "", "", keep
	if err := d.save(r); err != nil {
		return err
	}
	return d.pruneSnapshots(ctx, r, keep)
}

func (d *Driver) finishSnapshotRelease(ctx context.Context, r *record, keep int) error {
	if keep < 1 {
		return errors.New("snapshot retention must be positive")
	}
	if latestRecoveryPoint(r) == nil {
		return errors.New("E2B committed snapshot is missing; refusing release")
	}
	current, err := d.client.Get(ctx, r.Provider.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err == nil && !d.owns(current, r.ID) {
		return errors.New("E2B release ownership mismatch")
	}
	if err := d.deleteConfirmed(ctx, r.Provider.ID); err != nil {
		return err
	}
	r.Phase, r.BackupKeep = "paused", keep
	if err := d.save(r); err != nil {
		return err
	}
	return d.pruneSnapshots(ctx, r, keep)
}

func (d *Driver) Start(ctx context.Context, id string) error {
	return d.start(ctx, id, link.Agent{})
}

func (d *Driver) start(ctx context.Context, id string, a link.Agent) error {
	e, err := d.lockEntry(id)
	if err != nil {
		return err
	}
	defer e.mu.Unlock()
	if e.record.RunnerBinding != "" && e.record.LatestSnapshotID != "" && a.Key == "" {
		return errors.New("E2B snapshot requires a new Runner identity")
	}
	if e.record.Phase == "releasing" {
		// A source DELETE may have succeeded before its response or the phase
		// commit reached us. Finish that durable intent before restoring the
		// checkpoint; never create a second guest while release is uncertain.
		if err := d.finishSnapshotRelease(ctx, &e.record, e.record.BackupKeep); err != nil {
			return err
		}
	}
	if a.Key != "" || (e.record.Restore != nil && e.record.Phase != "deleting") {
		return d.restoreLatest(ctx, &e.record, a)
	}
	if e.record.Phase == "running" {
		h, err := d.refresh(ctx, &e.record)
		if err != nil {
			return err
		}
		if h.Status != driver.StatusRunning {
			return errors.New("E2B sandbox is not running")
		}
		return nil
	}
	if e.record.Phase != "paused" {
		return errors.New("E2B sandbox is not paused")
	}
	current, getErr := d.client.Get(ctx, e.record.Provider.ID)
	if errors.Is(getErr, ErrNotFound) {
		return d.restoreLatest(ctx, &e.record, a)
	}
	if getErr != nil {
		return getErr
	}
	if !d.knownGuest(&e.record, current) {
		return errors.New("E2B provider ownership or state mismatch")
	}
	// Persist the intent before Connect can replace the private credentials.
	// A peer may only finish this operation on the original guest.
	e.record.ConnectPending = true
	if err := d.save(&e.record); err != nil {
		return err
	}
	s, err := d.connectForResume(ctx, e.record.Provider.ID)
	if err != nil {
		return err
	}
	e.record.Provider.EnvdAccessToken = s.EnvdAccessToken
	e.record.Provider.TrafficAccessToken = s.TrafficAccessToken
	if s.Domain != "" {
		e.record.Provider.Domain = s.Domain
	}
	e.record.PausePending, e.record.ConnectPending = false, false
	e.record.Phase, e.record.LatestSnapshotID = "running", ""
	return d.save(&e.record)
}

func (d *Driver) cleanup(ctx context.Context, e *entry) error {
	if !d.currentEntry(e) {
		return nil
	}
	r := &e.record
	if r.Restore != nil {
		if err := d.discoverRestore(ctx, r); err != nil {
			return err
		}
		if r.Restore.SandboxID != "" && r.Restore.SandboxID != r.Provider.ID {
			current, err := d.client.Get(ctx, r.Restore.SandboxID)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
			if err == nil && (!d.owns(current, r.ID) || current.Metadata[restoreLabel] != r.Restore.Token) {
				return errors.New("E2B restore cleanup ownership mismatch")
			}
			if err := d.deleteConfirmed(ctx, r.Restore.SandboxID); err != nil {
				return err
			}
		}
		r.Restore = nil
		if err := d.save(r); err != nil {
			return err
		}
	}
	// A timed-out POST may have created a sandbox before its response was
	// received. Discover only our reserved owner+gateway metadata to retire it.
	if r.Provider.ID == "" {
		sandboxes, err := d.client.List(ctx, map[string]string{ownerLabel: d.opts.OwnerID, idLabel: r.ID, driverLabel: "e2b"})
		if err != nil {
			return err
		}
		for _, s := range sandboxes {
			if !d.owns(&s, r.ID) {
				continue
			}
			found := false
			for _, id := range r.CleanupIDs {
				found = found || id == s.ID
			}
			if !found {
				r.CleanupIDs = append(r.CleanupIDs, s.ID)
			}
		}
		if len(r.CleanupIDs) == 0 && time.Now().Before(r.UncertainUntil) {
			return errors.New("E2B create response uncertain; awaiting owned-sandbox reconciliation")
		}
		if len(r.CleanupIDs) > 0 {
			// An owned identity resolves the single uncertain create request.
			r.UncertainUntil = time.Time{}
			if err := d.save(r); err != nil {
				return err
			}
		}
		var cleanupErrors []error
		allReleased := true
		pendingIDs := make([]string, 0, len(r.CleanupIDs))
		for _, id := range r.CleanupIDs {
			if err := d.deleteConfirmed(ctx, id); err != nil {
				pendingIDs = append(pendingIDs, id)
				cleanupErrors = append(cleanupErrors, err)
				var pending *driver.CleanupPendingError
				allReleased = allReleased && errors.As(err, &pending) && pending.WorkloadReleased
			}
		}
		r.CleanupIDs = pendingIDs
		if err := d.save(r); err != nil {
			return err
		}
		if len(cleanupErrors) > 0 {
			if allReleased {
				return &driver.CleanupPendingError{WorkloadReleased: true}
			}
			// Do not return an individual released=true error when another
			// discovered workload has not confirmed exit.
			return &driver.CleanupPendingError{}
		}
	} else {
		current, err := d.client.Get(ctx, r.Provider.ID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err == nil && !d.owns(current, r.ID) {
			return errors.New("refusing to delete E2B sandbox owned by another gateway")
		}
		// The guest may already be gone while its snapshots still occupy disk.
		// Keep the authenticated provider identity until standard DELETE and GET agree.
		if err = d.deleteConfirmed(ctx, r.Provider.ID); err != nil {
			return err
		}
	}
	r.CaptureName, r.LatestSnapshotID = "", ""
	if err := d.pruneSnapshots(ctx, r, 0); err != nil {
		return &driver.CleanupPendingError{WorkloadReleased: true}
	}
	// Entry identity and journal retirement are one operation with respect to
	// Create. Never unlink a replacement's journal after an old snapshot ran.
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.entries[r.ID] != e {
		return nil
	}
	if err := d.opts.Cluster.Delete(ctx, "e2b/"+r.ID, r.revision); err != nil {
		return errors.New("cannot remove E2B recovery record")
	}
	delete(d.entries, r.ID)
	return nil
}
func (d *Driver) Destroy(ctx context.Context, id string) error {
	d.mu.Lock()
	e := d.entries[id]
	if e != nil && e.cancel != nil {
		e.cancel()
	}
	d.mu.Unlock()
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !d.currentEntry(e) {
		return nil
	}
	e.record.Phase = "deleting"
	saveErr := d.save(&e.record)
	cleanupErr := d.cleanup(ctx, e)
	return errors.Join(saveErr, cleanupErr)
}
func (o Options) validateReinstall(spec driver.Spec, preserveData bool) error {
	if preserveData {
		return errors.New("E2B reinstall with data preservation requires an explicit snapshot migration")
	}
	if spec.Env["GRASP_RUNTIME_URL"] == "" {
		return errors.New("E2B reinstall requires a runtime bootstrap before destruction")
	}
	_, err := o.profile(spec)
	return err
}

func (d *Driver) ValidateReinstall(spec driver.Spec, preserveData bool) error {
	return d.opts.validateReinstall(spec, preserveData)
}

func (d *Driver) Reinstall(ctx context.Context, spec driver.Spec, preserveData bool) error {
	if err := d.ValidateReinstall(spec, preserveData); err != nil {
		return err
	}
	if err := d.Destroy(ctx, spec.ID); err != nil {
		return err
	}
	_, err := d.Create(ctx, spec)
	return err
}
func (d *Driver) Logs(ctx context.Context, id string, tail int) (string, error) {
	e, err := d.lockEntry(id)
	if err != nil {
		return "", err
	}
	defer e.mu.Unlock()
	current, getErr := d.client.Get(ctx, e.record.Provider.ID)
	if getErr != nil {
		return "", getErr
	}
	if !d.owns(current, id) {
		return "", errors.New("E2B provider ownership mismatch")
	}
	content, err := d.guestLog(ctx, &e.record)
	if err != nil {
		return "", err
	}
	if tail <= 0 {
		tail = 200
	}
	return tailLines(content, tail), nil
}

// minRedactLen keeps short non-secret env values such as "1" or "0" from
// masking every matching character of the log.
const minRedactLen = 8

// guestLog reads a bounded bootstrap log from the same authenticated envd
// service that installs the bundle. No additional guest listener is required.
func (d *Driver) guestLog(ctx context.Context, r *record) (string, error) {
	content, err := d.client.bootstrapFile(ctx, &r.Provider, "bootstrap.log")
	if err != nil {
		return "", err
	}
	secrets := append(append([]string{}, r.Secrets...), d.opts.APIKey, r.Provider.EnvdAccessToken, r.Provider.TrafficAccessToken)
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, secret := range secrets {
		if len(secret) >= minRedactLen {
			content = strings.ReplaceAll(content, secret, "[redacted]")
		}
	}
	return content, nil
}

func tailLines(content string, n int) string {
	lines := strings.Split(content, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// A retired generation must not renew or clean up a newly created guest
// that reuses the same gateway ID.
func (d *Driver) renewEntry(ctx context.Context, e *entry, budget time.Duration) (bool, error) {
	if !e.mu.TryLock() {
		return false, nil
	}
	defer e.mu.Unlock()
	if !d.currentEntry(e) {
		return false, nil
	}
	if e.record.Phase == "running" {
		// The journal's EndAt describes creation, not the latest accepted
		// timeout. Only the live GET in renewLease can report a provider cap.
		// A backlog can bound a stuck GET, but a responding guest still needs
		// time for a second network round trip. Bound both by the normal limit.
		limit := max(budget, min(30*time.Second, d.opts.Lease/10))
		bounded, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		return e.needsCleanup(), d.renewLease(bounded, e, budget)
	}
	return e.needsCleanup(), nil
}

func (e *entry) needsCleanup() bool {
	if e.record.Phase == "deleting" {
		return true
	}
	for _, point := range e.record.RecoveryPoints {
		if point.Deleting {
			return true
		}
	}
	return false
}

func (d *Driver) cleanupEntry(ctx context.Context, e *entry) error {
	if !e.mu.TryLock() {
		return nil
	}
	defer e.mu.Unlock()
	if !d.currentEntry(e) {
		return nil
	}
	limit := 30 * time.Second
	if e.record.Phase == "running" {
		// Snapshot pruning shares the provider lock with renewals for this guest.
		limit = min(limit, d.opts.RenewInterval)
	}
	bounded, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if e.record.Phase == "deleting" {
		return d.cleanup(bounded, e)
	}
	return d.cleanupSnapshots(bounded, &e.record)
}

// Only a lookup that exhausted its own deadline can benefit from more
// lookup time. A timeout during SetTimeout used the full renewal window.
var errLeaseLookupTimeout = errors.New("E2B renewal lookup timed out")

func (d *Driver) renewLease(ctx context.Context, e *entry, lookupBudget time.Duration) error {
	lookup, cancel := context.WithTimeout(ctx, lookupBudget)
	defer cancel()
	s, err := d.client.Get(lookup, e.record.Provider.ID)
	if err != nil {
		if errors.Is(lookup.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return errors.Join(errLeaseLookupTimeout, err)
		}
		return err
	}
	if !d.owns(s, e.record.ID) {
		return errors.New("E2B lease renewal ownership mismatch")
	}
	if s.State == "paused" || s.State == "stopped" {
		return errors.New("E2B guest is not running")
	}
	d.checkLeaseCap(e, s, time.Now())
	return d.client.SetTimeout(ctx, s.ID, int(d.opts.Lease/time.Second))
}

// checkLeaseCap reports a provider that accepted earlier renewals but kept an
// earlier expiry, which E2B does silently at the team's maximum sandbox
// length. A renewed guest expires about one lease after the previous sweep;
// the margin tolerates one skipped sweep before calling it a cap.
func (d *Driver) checkLeaseCap(e *entry, s *Sandbox, now time.Time) {
	if s.EndAt.IsZero() || !s.EndAt.Before(now.Add(d.opts.Lease-3*d.opts.RenewInterval)) {
		return
	}
	if e.leaseCapAt.Equal(s.EndAt) {
		return
	}
	e.leaseCapAt = s.EndAt
	action := "kill"
	if d.opts.AutoPause {
		action = "pause"
	}
	log.Warn().
		Str("sandbox_id", e.record.ID).
		Time("provider_started_at", s.StartedAt).
		Time("expires_at", s.EndAt).
		Dur("lease", d.opts.Lease).
		Str("on_expiry", action).
		Msg("E2B lease renewal capped by the provider's maximum sandbox length")
}
