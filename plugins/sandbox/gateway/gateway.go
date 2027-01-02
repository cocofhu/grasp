package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/link"
	sandboxmsg "github.com/cocofhu/grasp/plugins/sandbox/messages"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
)

// RuntimeServices resolves the named streams of an authenticated allocation.
type RuntimeServices interface {
	DialTurn(context.Context, *Sandbox, string) (net.Conn, error)
	OpenStream(context.Context, string, string, link.Target) (net.Conn, error)
	Activity(context.Context, string, string) (GuestActivity, error)
	Resolve(*GWSandbox, string) (*GWSandbox, error)
}

// GatewayClient carries lifecycle requests to a configured HTTP(S) origin. Service streams use the same authenticated pool origin.
type GatewayClient struct {
	apiKey           string
	controlURL       string
	http             *http.Client
	id               string
	profile          string
	services         RuntimeServices
	pools            map[string]*GatewayClient
	bridge           *gatewayBridge
	observedDriver   atomic.Pointer[Driver]
	connectionTimers ConnectionTimers
}

type GatewayHTTPError struct {
	StatusCode int
	message    string
}

const PausePendingCode = "pause_pending"

var errObservationChanged = errors.New("gateway observation superseded")

var ErrPausePending = i18n.NewError(sandboxmsg.TurnPausePending, nil)

func (e *GatewayHTTPError) Error() string { return e.message }

// GatewayRecordMissing identifies a missing control-plane record. That alone
// is not proof that a resident sandbox's data-bearing resource is absent.
func GatewayRecordMissing(err error) bool {
	var e *GatewayHTTPError
	return errors.As(err, &e) && e.StatusCode == http.StatusNotFound
}

// NewPoolClient constructs a single pool client over the supplied control
// transport. Tests may supply a local service resolver.
func NewPoolClient(id, key, controlURL string, control http.RoundTripper, services RuntimeServices) *GatewayClient {
	g := &GatewayClient{
		id: id, apiKey: key, services: services, controlURL: strings.TrimSuffix(controlURL, "/"),
		http: &http.Client{
			Timeout: 60 * time.Second, Transport: control,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	g.pools = map[string]*GatewayClient{id: g}
	return g
}

// GWSandbox mirrors the gateway's sandboxDTO (see gateway internal/api/handlers.go).
// Endpoints contains only Server-local listeners allocated by RuntimeServices.
type GWSandbox struct {
	WorkspaceRevision string `json:"workspaceRevision,omitempty"`
	WorkloadReleased  bool   `json:"workloadReleased"`
	// RuntimeOffline distinguishes a running provider awaiting its Runtime
	// from a guest the provider is still creating.
	RunnerOnline   bool                              `json:"runnerOnline"`
	RuntimeOffline bool                              `json:"-"`
	RuntimeBinding string                            `json:"runtimeBinding,omitempty"`
	ID             string                            `json:"id"`
	Name           string                            `json:"name"`
	Status         sandboxstate.SandboxGatewayStatus `json:"status"`
	Image          string                            `json:"image"`
	Namespace      string                            `json:"namespace,omitempty"`
	Error          string                            `json:"error,omitempty"`
	Endpoints      map[string]string                 `json:"endpoints"`
	Labels         map[string]string                 `json:"labels,omitempty"`
	Resources      *GWResources                      `json:"resources,omitempty"`
	EnvKeys        []string                          `json:"envKeys,omitempty"`
	WorkspaceDir   string                            `json:"workspaceDir,omitempty"`
}

// GWResources is the optional per-sandbox resource limit block on create/get.
type GWResources struct {
	CPUCores float64 `json:"cpuCores,omitempty"`
	MemoryMB int64   `json:"memoryMB,omitempty"`
	DiskGi   int64   `json:"diskGi,omitempty"`
}

// Endpoint returns the reachable address for a named service.
func (sb *GWSandbox) Endpoint(key string) string {
	if sb == nil {
		return ""
	}
	return sb.Endpoints[key]
}

// hostPort splits an "host:port" endpoint into its parts. Returns ("",0) when
// absent or malformed.
func hostPortOf(addr string) (string, int) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", 0
	}
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return addr, 0
	}
	host := addr[:i]
	port, _ := strconv.Atoi(addr[i+1:])
	if host == "" {
		host = "127.0.0.1"
	}
	return host, port
}

// GWCreateRequest is the POST /api/v1/sandboxes body. It has no image: the
// gateway resolves its default image or the named Profile.
type GWCreateRequest struct {
	Bootstrap *link.Bootstrap `json:"bootstrap,omitempty"`
	// PoolID is a Server-side decision. Only the resolved binding is sent.
	PoolID       string            `json:"-"`
	Profile      string            `json:"profile,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Labels       map[string]string `json:"labels,omitempty"`
	WorkspaceDir string            `json:"workspaceDir,omitempty"`
	Mounts       []string          `json:"mounts,omitempty"`

	Resources *GWResources `json:"resources,omitempty"`
}

// Resolve the complete stored ID before composing the HTTP path. Only
// creation can select a default pool.
func (g *GatewayClient) sandboxControl(ctx context.Context, method, id, suffix string, body, out any) error {
	client, native, err := g.resolveID(id)
	if err != nil {
		return err
	}
	return client.requestControl(ctx, method, sandboxPath(native)+suffix, body, out)
}

// WithRequestID correlates control requests and direct private streams.
func WithRequestID(ctx context.Context, id string) context.Context {
	return link.WithRequestID(ctx, id)
}

func (g *GatewayClient) requestControl(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("gateway %q: cannot encode %s request", g.id, method)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.controlURL+path, rdr)
	if err != nil {
		return fmt.Errorf("gateway %q: invalid control request", g.id)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	link.SetRequestID(req)
	if g.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+g.apiKey)
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return g.controlFailure(ctx, method, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return g.controlFailure(ctx, method, err)
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		var failure struct {
			Code string `json:"error_code"`
		}
		if json.Unmarshal(data, &failure) == nil && failure.Code == PausePendingCode {
			return fmt.Errorf("gateway %q: %w", g.id, ErrPausePending)
		}
	}
	if resp.StatusCode >= 300 {
		return &GatewayHTTPError{StatusCode: resp.StatusCode,
			message: fmt.Sprintf("gateway %q: %s returned HTTP %d", g.id, method, resp.StatusCode)}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("gateway %q: invalid %s response", g.id, method)
		}
	}
	return nil
}

// Transport errors can include a URL or a peer-controlled redirect. Preserve
// cancellation and timeout semantics without exposing transport details.
func (g *GatewayClient) controlFailure(ctx context.Context, method string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("gateway %q: %s: %w", g.id, method, ctx.Err())
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("gateway %q: %s: %w", g.id, method, context.DeadlineExceeded)
	}
	return fmt.Errorf("gateway %q: %s control request failed", g.id, method)
}

// Create provisions a sandbox and returns the initial record (status usually
// "creating"; poll WaitRunning for endpoints).
func (g *GatewayClient) Create(ctx context.Context, req GWCreateRequest) (*GWSandbox, error) {
	client, err := g.creationPool(req.PoolID)
	if err != nil {
		return nil, err
	}
	if err := client.prepareCreate(ctx, &req); err != nil {
		return nil, err
	}
	order := client.bridge.begin()
	var sb GWSandbox
	if err := client.requestControl(ctx, http.MethodPost, inventoryPath, req, &sb); err != nil {
		return nil, err
	}
	// A concurrent inventory can finish before Create returns. Recheck the
	// acknowledged allocation without repeating the write.
	native := sb.ID
	created, err := client.adaptSandbox(&sb, true, order)
	if errors.Is(err, errObservationChanged) {
		return client.readGuest(ctx, native, true)
	}
	return created, err
}

// Get returns one sandbox by gateway id.
func (g *GatewayClient) Get(ctx context.Context, id string) (*GWSandbox, error) {
	return g.get(ctx, id, true)
}

// Inspect checks readiness without creating local service listeners.
func (g *GatewayClient) Inspect(ctx context.Context, id string) (*GWSandbox, error) {
	return g.get(ctx, id, false)
}

func (g *GatewayClient) get(ctx context.Context, id string, endpoints bool) (*GWSandbox, error) {
	client, nativeID, err := g.resolveID(id)
	if err != nil {
		return nil, err
	}
	sb, err := client.readGuest(ctx, nativeID, endpoints)
	if errors.Is(err, errObservationChanged) {
		return client.readGuest(ctx, nativeID, endpoints)
	}
	return sb, err
}

func (g *GatewayClient) readGuest(ctx context.Context, nativeID string, endpoints bool) (*GWSandbox, error) {
	order := g.bridge.begin()
	var sb GWSandbox
	if err := g.requestControl(ctx, http.MethodGet, sandboxPath(nativeID), nil, &sb); err != nil {
		return nil, err
	}
	if sb.ID != nativeID {
		return nil, fmt.Errorf("gateway %q returned a different sandbox ID", g.id)
	}
	return g.adaptSandbox(&sb, endpoints, order)
}

// List returns sandboxes the gateway knows about. Optional labelFilters are
// "key:value" pairs (AND) forwarded as repeated ?label= query params.
func (g *GatewayClient) List(ctx context.Context, labelFilters ...string) ([]GWSandbox, error) {
	path := inventoryPath
	if len(labelFilters) > 0 {
		q := url.Values{}
		for _, f := range labelFilters {
			f = strings.TrimSpace(f)
			if f == "" {
				continue
			}
			q.Add("label", f)
		}
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
	}
	inventory := g.inventory(ctx, path)
	if err := inventory.Err(); err != nil {
		return nil, err
	}
	return inventory.Guests, nil
}

// Destroy deletes a sandbox and its owned recovery points by gateway id.
// Success confirms backend API deletion, not physical host garbage collection.
func (g *GatewayClient) Destroy(ctx context.Context, id string) error {
	return g.releaseSandbox(ctx, http.MethodDelete, id, "", nil)
}

func (g *GatewayClient) releaseSandbox(ctx context.Context, method, id, suffix string, body any) error {
	client, native, err := g.resolveID(id)
	if err != nil {
		return err
	}
	order := client.bridge.begin()
	if err := client.requestControl(ctx, method, sandboxPath(native)+suffix, body, nil); err != nil {
		return err
	}
	if client.bridge != nil {
		client.bridge.observe(order, native, "")
	}
	return nil
}

// Stop saves and releases a sandbox by gateway id, retaining up to keep restore
// points. It does not expose or require a provider-private durability receipt.
func (g *GatewayClient) Stop(ctx context.Context, id string, keep int) error {
	return g.releaseSandbox(ctx, http.MethodPost, id, "/stop", map[string]int{"backupKeep": keep})
}

// Start (re)starts a stopped sandbox.
func (g *GatewayClient) Start(ctx context.Context, id string) error {
	return g.sandboxControl(ctx, http.MethodPost, id, "/start", nil, nil)
}

// GWStartOptions refreshes one stopped sandbox's bootstrap inputs without
// changing its workspace or resource layout.
type GWStartOptions struct {
	RuntimeBinding  string            `json:"runtimeBinding,omitempty"`
	BootstrapScript string            `json:"bootstrapScript"`
	Bootstrap       *link.Bootstrap   `json:"bootstrap,omitempty"`
	RestoreEnv      map[string]string `json:"restoreEnv,omitempty"`
	ReplaceEnvKeys  []string          `json:"replaceEnvKeys,omitempty"`
}

func (g *GatewayClient) StartPrepared(ctx context.Context, id string, opts GWStartOptions) error {
	return g.sandboxControl(ctx, http.MethodPost, id, "/start", opts, nil)
}

// LiveStatus returns the gateway's live driver status ("running"/"stopped"/
// "pending"/"not_found"/"error").
func (g *GatewayClient) LiveStatus(ctx context.Context, id string) (string, error) {
	var out struct {
		Status sandboxstate.SandboxObservationStatus `json:"status"`
	}
	if err := g.sandboxControl(ctx, http.MethodGet, id, "/status", nil, &out); err != nil {
		return "", err
	}
	if out.Status == sandboxstate.SandboxObservationRunning {
		sb, err := g.Inspect(ctx, id)
		if err != nil {
			return "", err
		}
		if sb.WorkspaceRevision != "" {
			return string(sandboxstate.SandboxObservationPending), nil
		}
		if sb.Status != sandboxstate.SandboxGatewayRunning {
			return "", link.ErrOffline
		}
	}
	return string(out.Status), nil
}

// Logs fetches PID1 combined stdout/stderr from the gateway control plane
// (GET /api/v1/sandboxes/:id/logs?tail=). Non-follow; empty content is a
// successful read with no output yet.
func (g *GatewayClient) Logs(ctx context.Context, id string, tail int) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", fmt.Errorf("sandbox id required")
	}
	if tail <= 0 {
		tail = 5000
	}
	suffix := fmt.Sprintf("/logs?tail=%d", tail)
	var out struct {
		Content string `json:"content"`
	}
	if err := g.sandboxControl(ctx, http.MethodGet, id, suffix, nil, &out); err != nil {
		return "", err
	}
	return out.Content, nil
}

// WaitRunning polls Get until the record is "running" with a resolved session
// endpoint, or the timeout/context elapses. An "error" status is returned as an
// error carrying the gateway's message.
func (g *GatewayClient) WaitRunning(ctx context.Context, id string, timeout time.Duration) (*GWSandbox, error) {
	return g.waitRunning(ctx, id, timeout, false)
}

func (g *GatewayClient) waitRunning(ctx context.Context, id string, timeout time.Duration, restore bool) (*GWSandbox, error) {
	deadline := time.Now().Add(timeout)
	var last *GWSandbox
	for {
		sb, err := g.Get(ctx, id)
		if err == nil {
			last = sb
			switch {
			case restore && sb.WorkspaceRevision != "":
				return sb, nil
			case sb.Status == sandboxstate.SandboxGatewayRunning && sb.Endpoint("session") != "":
				return sb, nil
			case sb.Status == sandboxstate.SandboxGatewayError:
				return sb, fmt.Errorf("sandbox %s error: %s", id, sb.Error)
			}
		} else {
			log.Ctx(ctx).Debug().Err(err).Str("id", id).Msg("gateway poll get failed (retrying)")
		}
		if time.Now().After(deadline) {
			if last != nil {
				return last, fmt.Errorf("sandbox %s not running after %s (status=%s)", id, timeout, last.Status)
			}
			return nil, fmt.Errorf("sandbox %s not running after %s", id, timeout)
		}
		select {
		case <-ctx.Done():
			return last, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// Driver probes the owning gateway. An empty id selects the creation gateway.
func (g *GatewayClient) Driver(ctx context.Context, id string) (string, error) {
	client, err := g.driverGateway(id)
	if err != nil {
		return "", err
	}
	return client.probeDriver(ctx)
}

func (g *GatewayClient) probeDriver(ctx context.Context) (string, error) {
	var health struct {
		Driver string `json:"driver"`
	}
	if err := g.requestControl(ctx, http.MethodGet, "/healthz", nil, &health); err != nil {
		return "", err
	}
	g.rememberDriver(health.Driver)
	return health.Driver, nil
}

// knownDriver returns the driver already observed for the owning gateway.
// An empty id refers to the gateway selected for a new sandbox.
func (g *GatewayClient) knownDriver(id string) Driver {
	client, err := g.driverGateway(id)
	if err != nil {
		return DriverUnset
	}
	if driver := client.observedDriver.Load(); driver != nil {
		return *driver
	}
	return DriverUnset
}

// DiscoverDrivers fills display metadata for connections whose driver was not
// learned during startup discovery.
func (g *GatewayClient) DiscoverDrivers(ctx context.Context) {
	for _, client := range g.connections() {
		if client.observedDriver.Load() == nil {
			_, _ = client.probeDriver(ctx)
		}
	}
}

func (g *GatewayClient) rememberDriver(value string) {
	driver := Driver(value)
	if recoveryKindForDriver(driver) != sandboxstate.SandboxRecoveryKindUnset {
		g.observedDriver.Store(&driver)
	}
}

func (g *GatewayClient) driverGateway(id string) (*GatewayClient, error) {
	if id == "" {
		return g, nil
	}
	client, _, err := g.resolveID(id)
	return client, err
}

// Cleanup keeps its original independent lifetime and inherits only the
// diagnostic key. Request cancellation must not interrupt deletion.
func detachedControl(ctx context.Context) context.Context {
	return link.WithRequestID(context.Background(), link.RequestID(ctx))
}
