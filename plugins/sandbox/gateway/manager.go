package gateway

import (
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"net"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	"github.com/cocofhu/grasp/link"
	hostingapi "github.com/cocofhu/grasp/plugins/code-hosting/api"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxrecords "github.com/cocofhu/grasp/plugins/sandbox/records/api/storage"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

// containerPrefix labels installation-managed sandboxes so they can be listed and
// reconciled apart from other owners sharing the gateway.
const containerPrefix = "grasp-sb-"

// managedByLabel records the owner of a gateway sandbox.
const (
	managedByLabel   = "grasp.managed"
	reservationLabel = "grasp.name" // client correlation id (pre-allocated)
)

// NewContainerName returns a fresh, unique correlation id used as a placeholder
// DB name (and a gateway label) before the gateway assigns the real sandbox id.
func NewContainerName() string {
	return containerPrefix + uuid.NewString()
}

// Manager creates and destroys sandboxes through the sandbox-gateway control
// plane and reaches them over SSH for data-plane operations (exec/files/
// terminal). It no longer talks to Docker directly — the gateway owns the
// container/pod lifecycle and image.
type Manager struct {
	key           DataPlaneKey
	executor      CommandExecutor
	resourceOwner string
	gw            *GatewayClient
	WorkspaceDir  string // default WORKSPACE_DIR inside the sandbox
	SSHUser       string // ssh login user (default root)
	// dataPlanePassword returns one sandbox's saved token, used only as that
	// sandbox's SSH password after publickey is refused. It is not a
	// process-wide password.
	dataPlanePassword func(sandboxID string) string

	inputs inputPublisher

	// createTimeout bounds how long Create waits for the gateway to report a
	// running sandbox with a resolved session endpoint.
	createTimeout    time.Duration
	memoryMB         int
	agentIdleTimeout time.Duration

	// blobs resolves blob:{id} attachments when opening ACP clients.
	blobs blob.Store

	// hostKeys holds per-launch TOFU SSH host keys for data-plane dials.
	hostKeys *hostKeyCache

	// runtime is the sandbox runtime bundle every new sandbox fetches at
	// start (GRASP_RUNTIME_URL).
	// Nil only in tests that do not exercise the bundle.
	runtime *RuntimeBundle
}

// ManagerOptions configures a gateway-backed Manager.
type ManagerOptions struct {
	// Executor provides command transport for this manager and its sandbox handles.
	Executor      CommandExecutor
	ResourceOwner string
	WorkspaceDir  string
	SSHUser       string
	SSHKey        DataPlaneKey
	// DataPlanePassword looks up one sandbox's token by gateway id. The token
	// is that sandbox's SSH password when its authorized key does not match.
	DataPlanePassword func(sandboxID string) string
	// InjectStore publishes the authorized bootstrap inputs for one allocation.
	InjectStore sandboxrecords.Bundles
	// CreateTimeout bounds how long Create waits for the gateway to report a
	// running sandbox with a resolved session endpoint. Must be >= the gateway's
	// own FinalizeTimeout, otherwise Grasp gives up before the gateway
	// finishes provisioning (large cold-start image pull + PVC attach + boot).
	// 0 → default (see NewManager).
	CreateTimeout    time.Duration
	MemoryMB         int
	AgentIdleTimeout time.Duration
	// Blobs resolves blob:{id} attachments for ACP chat turns.
	Blobs blob.Store
	// Runtime is the sandbox runtime bundle; the image cannot start without it.
	Runtime *RuntimeBundle
}

// Spec describes one sandbox to create. The sandbox is a generic agent runner:
// it takes a repo clone list (GIT_REPOS in Env) plus environment variables and
// leaves integration-specific behavior (git credentials, push, MR) to the image.
type Spec struct {
	// Public discovery data for the signed chat binding only.
	PlatformTools []map[string]any `json:"-"`
	// PoolID is the pool authorized for a new allocation. A saved sandbox
	// always uses its own binding, including during recovery.
	PoolID string `json:"-"`
	// Name is an optional caller-allocated correlation id (see NewContainerName)
	// recorded as a gateway label; the authoritative handle is the gateway id.
	Name string
	// Env vars injected into the sandbox. The repo clone list rides here as
	// GIT_REPOS (comma-separated name|url|branch). See EncodeRepos / RepoSpec.
	Env    map[string]string
	Mounts []string // extra docker "-v host:container[:ro]" specs (docker driver)
	// Labels are extra gateway labels for discovery/reconciliation.
	Labels map[string]string
	// ConfigHome, when set, is a host dir of AGENTS.md, skills and mcp.json published as
	// a .tgz and delivered in the pool bootstrap batch.
	ConfigHome string
	// ConfigRoot is the in-sandbox path for ConfigHome (default /root/.cursor).
	ConfigRoot string
	// WorkspaceDir overrides WORKSPACE_DIR for this sandbox.
	WorkspaceDir string
	// Resources are optional per-sandbox CPU/memory/disk limits for the gateway.
	Resources *GWResources
	// GitCredentials is the complete Git catalog for this sandbox, resolved
	// from the bound repositories. An empty catalog still owns transport: Git
	// identity never comes from Env.
	GitCredentials []hostingapi.GitCredential
}

// runtimeEnv is the environment common to provisioning and in-place switches.
func (spec Spec) runtimeEnv() map[string]string {
	env := map[string]string{}
	for k, v := range spec.Env {
		if gitCredentialEnv[k] {
			continue
		}
		env[k] = v
	}

	return env
}

// IDEDialer opens only the editor of one observed launch.
type IDEDialer func(context.Context) (net.Conn, error)

// Sandbox identifies a live allocation. Its service streams open on demand.
type Sandbox struct {
	// Executor provides command transport for standalone handles without a manager.
	Executor       CommandExecutor `json:"-"`
	worktreeLease  *worktreeLease
	runtimeBinding string
	restoreWriter  *workspaceWriter
	ID             string    // gateway sandbox id (authoritative handle)
	Image          string    // gateway-reported image of the existing container
	MemoryMB       int64     // gateway-resolved memory limit; 0 when not reported
	Host           string    // session endpoint host
	Port           int       // Server-local session adapter port
	IDE            IDEDialer `json:"-"`
	WorkspaceDir   string    // resolved WORKSPACE_DIR inside the sandbox
	ConfigRoot     string    // in-sandbox agent config root (e.g. /root/.cursor)
	// Password is the sandbox token the session API requires
	// (ACP_BRIDGE_PASSWORD). ACP() attaches it so the platform's client logs in
	// before dialing /ws.
	Password string
	// Blobs resolves Ref-backed prompt images before they are sent to the bridge.
	Blobs blob.Store
	mgr   *Manager
}

// NewManager builds a gateway-backed manager for a resource owner.
func NewManager(gw *GatewayClient, opts ManagerOptions) *Manager {
	if strings.TrimSpace(opts.ResourceOwner) == "" {
		panic("sandbox manager requires a resource owner")
	}
	ws := opts.WorkspaceDir
	if ws == "" {
		ws = "/root/workspace"
	}
	// Default sized for cold-start: large image pull + PVC attach + git clone +
	// boot before the gateway's session-port probe succeeds. Must stay >= the
	// gateway's FinalizeTimeout.
	createTimeout := opts.CreateTimeout
	if createTimeout <= 0 {
		createTimeout = 20 * time.Minute
	}
	return &Manager{
		key:               opts.SSHKey,
		memoryMB:          opts.MemoryMB,
		agentIdleTimeout:  opts.AgentIdleTimeout,
		executor:          opts.Executor,
		resourceOwner:     opts.ResourceOwner,
		gw:                gw,
		WorkspaceDir:      ws,
		SSHUser:           opts.SSHUser,
		dataPlanePassword: opts.DataPlanePassword,
		inputs:            inputPublisher{store: opts.InjectStore},
		createTimeout:     createTimeout,
		blobs:             opts.Blobs,
		hostKeys:          newHostKeyCache(),
		runtime:           opts.Runtime,
	}
}

// Runtime returns the sandbox runtime bundle (nil when not configured).
func (m *Manager) Runtime() *RuntimeBundle { return m.runtime }

// Gateway exposes the underlying REST client (for host/port resolution etc.).
func (m *Manager) Gateway() *GatewayClient { return m.gw }

// sandboxFromGW maps a gateway record's endpoints onto a Sandbox handle.
func (m *Manager) sandboxFromGW(sb *GWSandbox) (*Sandbox, error) {
	if err := sb.validateWorkspace(); err != nil {
		return nil, err
	}
	sh, sp := hostPortOf(sb.Endpoint("session"))
	out := &Sandbox{runtimeBinding: sb.RuntimeBinding,
		ID: sb.ID, Image: sb.Image, Host: sh, Port: sp,
		WorkspaceDir: sb.WorkspaceDir, mgr: m, Blobs: m.blobs,
	}
	if sb.Status == sandboxstate.SandboxGatewayRunning && sb.RunnerOnline && sb.RuntimeBinding != "" {
		out.IDE = out.serviceDialer(link.IDE)
	}
	if sb.Resources != nil {
		out.MemoryMB = sb.Resources.MemoryMB
	}
	return out, nil
}

// Workspace identity is fixed when a workload is created. A changed manager
// default must never redirect worktree operations on an existing sandbox.
func (sb *GWSandbox) validateWorkspace() error {
	dir := sb.WorkspaceDir
	if !path.IsAbs(dir) || dir == "/" || path.Clean(dir) != dir || strings.ContainsRune(dir, 0) {
		return fmt.Errorf("sandbox %s has no valid saved workspace directory", sb.ID)
	}
	return nil
}

// Create provisions a sandbox via the gateway, waits until it is running with a
// resolved session endpoint, and returns the handle. The caller should
// WaitForACPReady before connecting the ACP client.
func (m *Manager) Create(ctx context.Context, spec Spec) (*Sandbox, error) {
	if m.gw == nil {
		return nil, fmt.Errorf("sandbox manager has no gateway client configured")
	}
	workspaceDir := m.WorkspaceDir
	if spec.WorkspaceDir != "" {
		workspaceDir = spec.WorkspaceDir
	}
	configRoot := spec.ConfigRoot
	if configRoot == "" {
		configRoot = "/root/.cursor"
	}

	env := spec.runtimeEnv()
	bridgePassword := strings.TrimSpace(env[BridgePasswordEnv])
	if bridgePassword == "" {
		return nil, fmt.Errorf("sandbox spec missing %s", BridgePasswordEnv)
	}
	// Inner Docker (DinD): default SKIP_INNER_DOCKER=0 so startup.sh starts
	// dockerd. Callers may set SKIP_INNER_DOCKER=1 to skip (faster boot).
	if _, ok := env["SKIP_INNER_DOCKER"]; !ok {
		env["SKIP_INNER_DOCKER"] = "0"
	}
	// Inject the shared public key so we can reach the sandbox over SSH.
	if authKey := m.key.authorized; authKey != "" {
		if existing := strings.TrimSpace(env["SSH_KEY"]); existing == "" {
			env["SSH_KEY"] = authKey
		} else {
			env["SSH_KEY"] = existing + "\n" + authKey
		}
	}

	labels := make(map[string]string, len(spec.Labels)+2)
	maps.Copy(labels, spec.Labels)
	if spec.Name != "" {
		labels[reservationLabel] = spec.Name
	}
	labels[managedByLabel] = m.resourceOwner

	req := GWCreateRequest{
		PoolID:       spec.PoolID,
		Env:          env,
		Labels:       labels,
		WorkspaceDir: workspaceDir,
		Mounts:       spec.Mounts,
		Resources:    withDefaultMemory(spec.Resources, m.memoryMB),
	}
	var runtimeData []byte
	if m.runtime != nil {
		data, _, err := m.runtime.Current()
		if err != nil {
			return nil, err
		}
		runtimeData = data
	}
	var bundleGrant string
	if m.inputs.store != nil || runtimeData != nil || spec.ConfigHome != "" || len(spec.GitCredentials) != 0 {
		inj, err := m.inputs.publish(ctx, spec.Name, spec.ConfigHome, configRoot, spec.GitCredentials, runtimeData)
		if err != nil {
			return nil, fmt.Errorf("prepare sandbox inputs: %w", err)
		}
		req.Bootstrap = inj
		bundleGrant = inj.Grant
	}

	running, err := m.launchGuest(ctx, spec.Name, req, bundleGrant)
	if err != nil {
		return nil, err
	}
	sb, err := m.sandboxFromGW(running)
	if err != nil {
		return nil, err
	}
	sb.ConfigRoot = configRoot
	// Carry the acp-bridge secret so ACP() / WaitForACPReady can log in.
	sb.Password = bridgePassword
	return sb, nil
}

// UnreadyProject identifies an acknowledged create whose readiness probe
// failed. Only the controller still holding the reservation can discard it.
type UnreadyProject struct {
	ID    string
	Cause error
}

func (e *UnreadyProject) Error() string { return "sandbox not ready: " + e.Cause.Error() }
func (e *UnreadyProject) Unwrap() error { return e.Cause }

// launchGuest owns the gateway request and any cleanup after an acknowledged
// creation. If the result is uncertain, the guest may still need its inputs.
func (m *Manager) launchGuest(ctx context.Context, name string, req GWCreateRequest, bundleGrant string) (*GWSandbox, error) {
	repoCount := 0
	if r := strings.TrimSpace(req.Env["GIT_REPOS"]); r != "" {
		repoCount = strings.Count(r, ",") + 1
	}
	created, err := m.gw.Create(ctx, req)
	if err != nil {
		// A lost response may hide an accepted create. Let the normal TTL
		// cover bootstrap while the caller reconciles by reservation name.
		return nil, fmt.Errorf("gateway create: %w", err)
	}
	log.Ctx(ctx).Info().Str("id", created.ID).Str("reservation_ref", apperr.DiagnosticRef(name)).
		Int("repos", repoCount).Int("env_vars", len(req.Env)).Msg("sandbox create (gateway)")

	running, err := m.gw.WaitRunning(ctx, created.ID, m.createTimeout)
	if err != nil {
		if req.Env["GRASP_PROJECT_RUNTIME"] == "1" {
			return nil, &UnreadyProject{ID: created.ID, Cause: err}
		}
		if destroyErr := m.gw.Destroy(detachedControl(ctx), created.ID); destroyErr == nil {
			m.inputs.revoke(ctx, bundleGrant)
		}
		return nil, fmt.Errorf("sandbox not ready: %w", err)
	}
	return running, nil
}

// Attach rebuilds a Sandbox handle for an existing gateway sandbox by id.
// When a per-sandbox token lookup is configured, the handle's password is that
// token so a later data-plane dial can recover a key mismatch.
func (m *Manager) Attach(ctx context.Context, id string) (*Sandbox, error) {
	return m.AttachWithToken(ctx, id, "")
}

// AttachWithToken uses the credential from the authorized resident record.
// A caller without a token uses the manager's per-sandbox lookup.
func (m *Manager) AttachWithToken(ctx context.Context, id, token string) (*Sandbox, error) {
	if m.gw == nil {
		return nil, fmt.Errorf("no gateway client")
	}
	sb, err := m.gw.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if sb.Status != sandboxstate.SandboxGatewayRunning {
		return nil, fmt.Errorf("sandbox %s is not running (status=%s)", id, sb.Status)
	}
	out, err := m.sandboxFromGW(sb)
	if err != nil {
		return nil, err
	}
	if p := strings.TrimSpace(token); p != "" {
		out.Password = p
	} else if m.dataPlanePassword != nil {
		out.Password = m.dataPlanePassword(out.ID)
	}
	return out, nil
}

// DestroyByName removes a sandbox by gateway id (best effort).
func (m *Manager) DestroyByName(ctx context.Context, id string) error {
	if m.gw == nil || strings.TrimSpace(id) == "" {
		return nil
	}
	if err := m.gw.Destroy(ctx, id); err != nil {
		return err
	}
	m.hostKeys.forget(id)
	return nil
}

// Logs fetches PID1 combined stdout/stderr via the gateway control plane.
// id is the gateway sandbox id (stored as the resident name). Empty content
// with a nil error means a successful read with no output yet.
func (m *Manager) Logs(ctx context.Context, id string, tail int) (string, error) {
	if m.gw == nil {
		return "", fmt.Errorf("sandbox manager has no gateway client configured")
	}
	if strings.TrimSpace(id) == "" {
		return "", fmt.Errorf("sandbox id required")
	}
	if tail <= 0 {
		tail = 5000
	}
	return m.gw.Logs(ctx, id, tail)
}

// normalizeGWStatus maps gateway/driver status to the docker-like vocabulary the
// rest of the server expects ("running"/"exited"/"not_found"/…).
func normalizeGWStatus(s string) string {
	switch s {
	case string(sandboxstate.SandboxGatewayRunning):
		return string(sandboxstate.SandboxObservationRunning)
	case string(sandboxstate.SandboxGatewayStopped):
		return string(sandboxstate.SandboxObservationExited)
	case "":
		return string(sandboxstate.SandboxObservationNotFound)
	default:
		return s
	}
}

// Status returns "running", "exited", "creating", "not_found", … for a sandbox.
// A failed probe is "unknown"; only a gateway without the record is "not_found".
func (m *Manager) Status(ctx context.Context, id string) string {
	if m.gw == nil || strings.TrimSpace(id) == "" {
		return "not_found"
	}
	st, err := m.ProbeStatus(ctx, id)
	if err == nil {
		return st
	}
	if GatewayRecordMissing(err) {
		return "not_found"
	}
	return "unknown"
}

// ProbeStatus preserves observation errors. Lifecycle decisions must use this
// instead of Status: an unavailable gateway is not proof that data is gone.
func (m *Manager) ProbeStatus(ctx context.Context, id string) (string, error) {
	if m.gw == nil || strings.TrimSpace(id) == "" {
		return "", fmt.Errorf("sandbox gateway or id is missing")
	}
	st, err := m.gw.LiveStatus(ctx, id)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(st) == "" {
		return "", fmt.Errorf("gateway returned an empty sandbox status")
	}
	return normalizeGWStatus(st), nil
}

// CorrelationNameKey is the label that binds a gateway sandbox to the
// pre-allocated local placeholder name (see NewContainerName / Spec.Name).
func CorrelationNameKey() string { return reservationLabel }

// OpenTerminal uses the same SSH credentials and host pin as a command,
// but opens only the terminal service on this already attached launch.
func (s *Sandbox) OpenTerminal(ctx context.Context, dir string) (*SSHTerminal, error) {
	return s.sshCredentials(link.Terminal).openTerminal(ctx, dir)
}

// SessionHost returns the host of the current local session adapter.
func (m *Manager) SessionHost(ctx context.Context, id string) (string, error) {
	addr, err := m.EndpointAddr(ctx, id, "session")
	if err != nil {
		return "", err
	}
	host, _ := hostPortOf(addr)
	if host == "" {
		return "", fmt.Errorf("no reachable host for sandbox %s", id)
	}
	return host, nil
}

// ConnectionID returns the owning gateway connection ID for sandbox id.
func (m *Manager) ConnectionID(id string) (string, error) {
	if m.gw == nil {
		return "", fmt.Errorf("no gateway client")
	}
	return m.gw.ConnectionID(id)
}

// ApplicationDialer binds a validated app port to one observed launch. Inspect
// does not create local listeners. Each call opens a separate pool stream.
func (m *Manager) ApplicationDialer(ctx context.Context, id string, port int) (func(context.Context) (net.Conn, error), error) {
	if m.gw == nil {
		return nil, link.ErrOffline
	}
	if port <= 0 || port > 65535 {
		return nil, link.ErrService
	}
	target := link.Target{Service: link.Application, Port: uint16(port)}
	if !target.Valid() {
		return nil, link.ErrService
	}
	gw := m.gw
	sb, err := gw.Inspect(ctx, id)
	if err != nil {
		return nil, err
	}
	if sb.Status != sandboxstate.SandboxGatewayRunning || !sb.RunnerOnline || sb.RuntimeBinding == "" {
		return nil, link.ErrOffline
	}
	binding := sb.RuntimeBinding
	return func(ctx context.Context) (net.Conn, error) {
		return gw.openRuntime(ctx, id, binding, target)
	}, nil
}

// EndpointAddr resolves a named service on the current Runtime allocation.
func (m *Manager) EndpointAddr(ctx context.Context, id, key string) (string, error) {
	if m.gw == nil {
		return "", fmt.Errorf("no gateway client")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("empty endpoint key")
	}
	sb, err := m.gw.Get(ctx, id)
	if err != nil {
		return "", err
	}
	addr := strings.TrimSpace(sb.Endpoint(key))
	if addr == "" {
		return "", fmt.Errorf("sandbox %s has no %q endpoint", id, key)
	}
	return addr, nil
}

// Exec runs a command on a named sandbox over SSH and returns combined output.
// Each argv fragment must pass validateShellArg (via newSafeCmd).
func (m *Manager) Exec(ctx context.Context, id string, timeout time.Duration, cmd ...string) (string, error) {
	sb, err := m.Attach(ctx, id)
	if err != nil {
		return "", err
	}
	return sb.Exec(ctx, timeout, cmd...)
}

// ExecScript runs interpreter with script on stdin (argv is only the
// interpreter and "-s"). Use this instead of embedding shell scripts in Exec
// argv so metacharacters never reach Session.Start/Run.
func (m *Manager) ExecScript(ctx context.Context, id string, timeout time.Duration, interpreter, script string) (string, error) {
	run, err := m.PrepareScript(ctx, id, timeout, interpreter, script)
	if err != nil {
		return "", err
	}
	return run(ctx)
}

// PrepareScript resolves the launch and its credentials before the caller
// takes a database lock. No command runs until the returned function is called.
func (m *Manager) PrepareScript(ctx context.Context, id string, timeout time.Duration, interpreter, script string) (func(context.Context) (string, error), error) {
	sb, err := m.Attach(ctx, id)
	if err != nil {
		return nil, err
	}
	return sb.prepareScript(timeout, interpreter, script)
}

// --- Sandbox data-plane (over SSH) -------------------------------------------

func (s *Sandbox) dataPlanePassword() string {
	if s == nil {
		return ""
	}
	if p := strings.TrimSpace(s.Password); p != "" {
		return p
	}
	if s.mgr != nil && s.mgr.dataPlanePassword != nil && strings.TrimSpace(s.ID) != "" {
		return strings.TrimSpace(s.mgr.dataPlanePassword(s.ID))
	}
	return ""
}

func (s *Sandbox) serviceDialer(service link.Service) func(context.Context) (net.Conn, error) {
	if s.mgr == nil || s.mgr.gw == nil || s.mgr.gw.services == nil {
		return nil
	}
	gw, id, binding := s.mgr.gw, s.ID, s.runtimeBinding
	target := link.Target{Service: service}
	// Until workspace confirmation, only the exclusive writer may open SSH.
	// Capture the grant and launch together so a retired handle cannot follow a resume.
	if writer := s.restoreWriter; writer != nil {
		if service != link.SSH {
			return nil
		}
		return func(ctx context.Context) (net.Conn, error) {
			client, native, err := gw.resolveID(id)
			if err != nil {
				return nil, err
			}
			return client.openStream(ctx, native, binding, target, writer)
		}
	}
	return func(ctx context.Context) (net.Conn, error) {
		return gw.openRuntime(ctx, id, binding, target)
	}
}

func (s *Sandbox) creds() sshCreds {
	return s.sshCredentials(link.SSH)
}

func (s *Sandbox) sshCredentials(service link.Service) sshCreds {
	id, binding := s.ID, s.runtimeBinding
	c := sshCreds{executor: s.Executor, user: "root", host: sshHost{id, binding}, password: s.dataPlanePassword()}
	if m := s.mgr; m != nil {
		c.executor = m.executor
		c.signer, c.authKey, c.hostKeys = m.key.signer, m.key.authorized, m.hostKeys
		if m.SSHUser != "" {
			c.user = m.SSHUser
		}
		c.open = s.serviceDialer(service)
	}
	return c
}

func (s *Sandbox) resolvePath(path string) string {
	if strings.HasPrefix(path, "/") {
		return path
	}
	return strings.TrimRight(s.WorkspaceDir, "/") + "/" + path
}

// ReadFile reads a file from inside the sandbox (relative paths resolve against
// WORKSPACE_DIR).
func (s *Sandbox) ReadFile(ctx context.Context, path string) ([]byte, error) {
	cmd, err := newSafeCmd("cat", "--", s.resolvePath(path))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	out, err := s.creds().run(ctx, 20*time.Second, cmd)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return out, nil
}

// WriteFile writes content to a path inside the sandbox, creating parent dirs.
func (s *Sandbox) WriteFile(ctx context.Context, path string, content []byte) error {
	resolved := s.resolvePath(path)
	dir := resolved
	if i := strings.LastIndex(resolved, "/"); i > 0 {
		dir = resolved[:i]
	}
	mkdirCmd, err := newSafeCmd("mkdir", "-p", dir)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if out, err := s.creds().run(ctx, 20*time.Second, mkdirCmd); err != nil {
		return fmt.Errorf("write %s: mkdir: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	teeCmd, err := newSafeCmd("tee", resolved)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	out, err := s.creds().runInput(ctx, 20*time.Second, teeCmd, strings.NewReader(string(content)))
	if err != nil {
		return fmt.Errorf("write %s: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// WriteFileAtomic replaces path with content (mode 0600) so readers see either
// the old or the new file, never a partial one. The content travels base64
// encoded on the script's stdin, so it is neither on a command line nor echoed
// into errors.
func (s *Sandbox) WriteFileAtomic(ctx context.Context, path string, content []byte) error {
	resolved := s.resolvePath(path)
	if err := validateShellArg(resolved); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	dir := resolved
	if i := strings.LastIndex(resolved, "/"); i > 0 {
		dir = resolved[:i]
	}
	script := "set -e\numask 077\n" +
		"f=" + ShellQuote(resolved) + "\n" +
		"t=\"$f.tmp.$$\"\n" +
		"mkdir -p " + ShellQuote(dir) + "\n" +
		"trap 'rm -f \"$t\"' EXIT\n" +
		"base64 -d > \"$t\" <<'GRASP_EOF'\n" +
		base64.StdEncoding.EncodeToString(content) + "\n" +
		"GRASP_EOF\n" +
		"chmod 600 \"$t\"\n" +
		"mv -f \"$t\" \"$f\"\n" +
		"trap - EXIT\n"
	sc, err := newSafeCmd("bash", "-s")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if out, err := s.creds().runInput(ctx, 20*time.Second, sc, strings.NewReader(script)); err != nil {
		return fmt.Errorf("write %s: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Exec runs an arbitrary command inside the sandbox over SSH.
// Each argv fragment must pass validateShellArg; shell scripts belong in ExecScript.
func (s *Sandbox) Exec(ctx context.Context, timeout time.Duration, cmd ...string) (string, error) {
	sc, err := newSafeCmd(cmd...)
	if err != nil {
		return "", err
	}
	out, err := s.creds().run(ctx, timeout, sc)
	return strings.TrimSpace(string(out)), err
}

// ExecScript runs interpreter -s with script on stdin so script body never
// appears on the Session.Start/Run command line (CodeQL #11).
func (s *Sandbox) ExecScript(ctx context.Context, timeout time.Duration, interpreter, script string) (string, error) {
	run, err := s.prepareScript(timeout, interpreter, script)
	if err != nil {
		return "", err
	}
	return run(ctx)
}

func (s *Sandbox) prepareScript(timeout time.Duration, interpreter, script string) (func(context.Context) (string, error), error) {
	sc, err := newSafeCmd(interpreter, "-s")
	if err != nil {
		return nil, err
	}
	creds := s.creds()
	return func(ctx context.Context) (string, error) {
		out, err := creds.runInput(ctx, timeout, sc, strings.NewReader(script))
		return strings.TrimSpace(string(out)), err
	}, nil
}

// Destroy removes the sandbox via the gateway (best effort).
func (s *Sandbox) Destroy(ctx context.Context) {
	if s == nil || s.mgr == nil {
		return
	}
	if err := s.mgr.DestroyByName(ctx, s.ID); err != nil {
		log.Warn().Err(err).Str("id", s.ID).Msg("sandbox destroy failed")
	}
}

// ACP returns a new ACP client wired to this sandbox's session endpoint,
// pre-authenticated with the sandbox token when the bridge requires it.
func (s *Sandbox) ACP() *ACPClient {
	c := NewACPClient(s.Host, s.Port).WithPassword(s.Password).WithRuntimeBinding(s.runtimeBinding)
	if s.mgr != nil {
		c.WithIdleTimeout(s.mgr.agentIdleTimeout)
		if s.mgr.gw != nil && s.mgr.gw.services != nil {
			c.WithTurnDialer(func(ctx context.Context, op string) (net.Conn, error) { return s.mgr.gw.services.DialTurn(ctx, s, op) })
		}
	}
	if s.Blobs != nil {
		c = c.WithBlobs(s.Blobs)
	}
	return c
}

// shellArgPattern is the allowlist for remote shell argv fragments (CodeQL #11).
// Values outside this set never reach sess.Start/Run via safeCmd.render.
var shellArgPattern = regexp.MustCompile(`^[A-Za-z0-9_./:@%+=,-]+$`)

func validateShellArg(s string) error {
	if s == "" {
		return fmt.Errorf("empty shell argument")
	}
	if strings.ContainsRune(s, 0) {
		return fmt.Errorf("shell argument contains NUL")
	}
	if strings.Contains(s, "..") {
		return fmt.Errorf("shell argument must not contain '..'")
	}
	if !shellArgPattern.MatchString(s) {
		return fmt.Errorf("shell argument contains disallowed characters")
	}
	return nil
}

// ShellQuote quotes s as one POSIX shell word.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
