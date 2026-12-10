package sandboxgw

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/previewexpose"
	"github.com/cocofhu/grasp/internal/prompts"
)

// GatewayClient owns provider-neutral control and data connections. Legacy
// clients use returned endpoints directly; configured gateway transport adapts
// them to private local listeners backed by authenticated gateway TCP channels.
type GatewayClient struct {
	baseURL          string // e.g. http://127.0.0.1:8899
	apiKey           string // Authorization: Bearer <key>; empty = no auth header
	http             *http.Client
	id               string
	profile          string
	transport        previewexpose.GatewayTransport
	gateways         map[string]*GatewayClient
	defaultGateway   string
	bridge           *gatewayBridge
	observedDriver   atomic.Pointer[Driver]
	connectionTimers ConnectionTimers
}

type GatewayHTTPError struct {
	StatusCode int
	message    string
}

// ErrGatewayTransport identifies discovery/channel failures. A missing v2
// route must never be mistaken for a missing data-bearing sandbox record.
var ErrGatewayTransport = errors.New("sandbox gateway transport unavailable")

const PausePendingCode = "pause_pending"

var ErrPausePending = prompts.NewError(prompts.TurnPausePending, nil)

func (e *GatewayHTTPError) Error() string { return e.message }

// GatewayRecordMissing identifies a missing control-plane record. That alone
// is not proof that a resident sandbox's data-bearing resource is absent.
func GatewayRecordMissing(err error) bool {
	var e *GatewayHTTPError
	return !errors.Is(err, ErrGatewayTransport) && errors.As(err, &e) && e.StatusCode == http.StatusNotFound
}

// NewGatewayClient builds a client for baseURL. A trailing slash is trimmed.
func NewGatewayClient(baseURL, apiKey string) *GatewayClient {
	return &GatewayClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		http:    &http.Client{Timeout: 60 * time.Second},
	}
}

// BaseURL returns the configured gateway base URL.
func (g *GatewayClient) BaseURL() string { return g.baseURL }

// GWSandbox mirrors the gateway's sandboxDTO (see gateway internal/api/handlers.go).
// Endpoints maps both named keys (session/ide/ssh/cdp/novnc) and raw port
// numbers ("8765", "3000", …) to a reachable "host:port" address.
type GWSandbox struct {
	ID           string                      `json:"id"`
	Name         string                      `json:"name"`
	Status       models.SandboxGatewayStatus `json:"status"`
	Image        string                      `json:"image"`
	Namespace    string                      `json:"namespace,omitempty"`
	Error        string                      `json:"error,omitempty"`
	Endpoints    map[string]string           `json:"endpoints"`
	Labels       map[string]string           `json:"labels,omitempty"`
	Resources    *GWResources                `json:"resources,omitempty"`
	EnvKeys      []string                    `json:"envKeys,omitempty"`
	WorkspaceDir string                      `json:"workspaceDir,omitempty"`
}

// GWResources is the optional per-sandbox resource limit block on create/get.
type GWResources struct {
	CPUCores float64 `json:"cpuCores,omitempty"`
	MemoryMB int64   `json:"memoryMB,omitempty"`
	DiskGi   int64   `json:"diskGi,omitempty"`
}

// Endpoint returns the reachable address for a named or numeric port key.
func (s *GWSandbox) Endpoint(key string) string {
	if s == nil {
		return ""
	}
	return s.Endpoints[key]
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
	Profile      string            `json:"profile,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Labels       map[string]string `json:"labels,omitempty"`
	WorkspaceDir string            `json:"workspaceDir,omitempty"`
	Ports        []int             `json:"ports,omitempty"`
	Mounts       []string          `json:"mounts,omitempty"`
	Config       *GWConfigInject   `json:"config,omitempty"`
	Resources    *GWResources      `json:"resources,omitempty"`
}

// GWConfigInject mirrors the gateway create `config` block.
// Prefer BundleURL (+ Headers) so startup.sh extracts into ConfigRoot before
// services start (remote K8s). HostPath is docker same-host bind-mount only
// and must not be used for remote pods.
type GWConfigInject struct {
	ConfigRoot string `json:"configRoot,omitempty"`
	HostPath   string `json:"hostPath,omitempty"`
	BundleURL  string `json:"bundleUrl,omitempty"`
	Headers    string `json:"headers,omitempty"` // e.g. "Authorization: Bearer <token>"
}

func (g *GatewayClient) do(ctx context.Context, method, path string, body any, out any) error {
	client, routedPath, err := g.routePath(path)
	if err != nil {
		return err
	}
	return client.doDirect(ctx, method, routedPath, body, out)
}

func (g *GatewayClient) doDirect(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.baseURL+path, rdr)
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if g.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+g.apiKey)
	}
	resp, err := g.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read %s %s response: %w", method, path, err)
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		var failure struct {
			Code string `json:"error_code"`
		}
		if json.Unmarshal(data, &failure) == nil && failure.Code == PausePendingCode {
			return ErrPausePending
		}
	}
	if resp.StatusCode >= 300 {
		return &GatewayHTTPError{StatusCode: resp.StatusCode,
			message: fmt.Sprintf("gateway %s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode %s %s response: %w", method, path, err)
		}
	}
	return nil
}

// Create provisions a sandbox and returns the initial record (status usually
// "creating"; poll WaitRunning for endpoints).
func (g *GatewayClient) Create(ctx context.Context, req GWCreateRequest) (*GWSandbox, error) {
	client := g.creationGateway()
	if err := client.prepareCreate(ctx, &req); err != nil {
		return nil, err
	}
	var sb GWSandbox
	if err := client.doDirect(ctx, http.MethodPost, "/api/v1/sandboxes", req, &sb); err != nil {
		return nil, err
	}
	return client.adaptSandbox(ctx, &sb)
}

// Get returns one sandbox by gateway id.
func (g *GatewayClient) Get(ctx context.Context, id string) (*GWSandbox, error) {
	client, nativeID, err := g.resolveID(id)
	if err != nil {
		return nil, err
	}
	var sb GWSandbox
	if err := client.doDirect(ctx, http.MethodGet, "/api/v1/sandboxes/"+url.PathEscape(nativeID), nil, &sb); err != nil {
		return nil, err
	}
	// Legacy bare IDs stay bare even when this URL is also a named connection.
	return client.adaptSandboxID(ctx, &sb, id)
}

// List returns sandboxes the gateway knows about. Optional labelFilters are
// "key:value" pairs (AND) forwarded as repeated ?label= query params.
func (g *GatewayClient) List(ctx context.Context, labelFilters ...string) ([]GWSandbox, error) {
	path := "/api/v1/sandboxes"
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
	return g.listGateways(ctx, path)
}

// Destroy deletes a sandbox and its owned recovery points by gateway id.
// Success confirms backend API deletion, not physical host garbage collection.
func (g *GatewayClient) Destroy(ctx context.Context, id string) error {
	if err := g.do(ctx, http.MethodDelete, "/api/v1/sandboxes/"+id, nil, nil); err != nil {
		return err
	}
	if client, nativeID, err := g.resolveID(id); err == nil && client.bridge != nil {
		client.bridge.remove(nativeID)
	}
	return nil
}

// Stop saves and releases a sandbox by gateway id, retaining up to keep restore
// points. It does not expose or require a provider-private durability receipt.
func (g *GatewayClient) Stop(ctx context.Context, id string, keep int) error {
	return g.do(ctx, http.MethodPost, "/api/v1/sandboxes/"+id+"/stop", map[string]int{"backupKeep": keep}, nil)
}

// Start (re)starts a stopped sandbox.
func (g *GatewayClient) Start(ctx context.Context, id string) error {
	return g.do(ctx, http.MethodPost, "/api/v1/sandboxes/"+id+"/start", nil, nil)
}

// GWStartOptions refreshes one stopped sandbox's bootstrap inputs without
// creating a replacement. BootstrapScript migrates existing Docker containers;
// RuntimeURL/Headers also let Kubernetes cold starts fetch a fresh bundle.
type GWStartOptions struct {
	BootstrapScript string            `json:"bootstrapScript"`
	RuntimeURL      string            `json:"runtimeUrl"`
	RuntimeHeaders  string            `json:"runtimeHeaders"`
	RestoreEnv      map[string]string `json:"restoreEnv,omitempty"`
	ReplaceEnvKeys  []string          `json:"replaceEnvKeys,omitempty"`
}

func (g *GatewayClient) StartPrepared(ctx context.Context, id string, opts GWStartOptions) error {
	return g.do(ctx, http.MethodPost, "/api/v1/sandboxes/"+id+"/start", opts, nil)
}

// LiveStatus returns the gateway's live driver status ("running"/"stopped"/
// "pending"/"not_found"/"error").
func (g *GatewayClient) LiveStatus(ctx context.Context, id string) (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	if err := g.do(ctx, http.MethodGet, "/api/v1/sandboxes/"+id+"/status", nil, &out); err != nil {
		return "", err
	}
	return out.Status, nil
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
	path := fmt.Sprintf("/api/v1/sandboxes/%s/logs?tail=%d", url.PathEscape(id), tail)
	var out struct {
		Content string `json:"content"`
	}
	if err := g.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return "", err
	}
	return out.Content, nil
}

// WaitRunning polls Get until the record is "running" with a resolved session
// endpoint, or the timeout/context elapses. An "error" status is returned as an
// error carrying the gateway's message.
func (g *GatewayClient) WaitRunning(ctx context.Context, id string, timeout time.Duration) (*GWSandbox, error) {
	deadline := time.Now().Add(timeout)
	var last *GWSandbox
	for {
		sb, err := g.Get(ctx, id)
		if err == nil {
			last = sb
			switch {
			case sb.Status == models.SandboxGatewayRunning && sb.Endpoint("session") != "":
				return sb, nil
			case sb.Status == models.SandboxGatewayError:
				return sb, fmt.Errorf("sandbox %s error: %s", id, sb.Error)
			}
		} else {
			log.Debug().Err(err).Str("id", id).Msg("gateway poll get failed (retrying)")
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
	if err := g.doDirect(ctx, http.MethodGet, "/healthz", nil, &health); err != nil {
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
// learned during startup discovery, including legacy gateways.
func (g *GatewayClient) DiscoverDrivers(ctx context.Context) {
	for _, client := range g.connections() {
		if client.baseURL != "" && client.observedDriver.Load() == nil {
			_, _ = client.probeDriver(ctx)
		}
	}
}

func (g *GatewayClient) rememberDriver(value string) {
	driver := Driver(value)
	if recoveryKindForDriver(driver) != models.SandboxRecoveryKindUnset {
		g.observedDriver.Store(&driver)
	}
}

func (g *GatewayClient) driverGateway(id string) (*GatewayClient, error) {
	if id == "" {
		return g.creationGateway(), nil
	}
	client, _, err := g.resolveID(id)
	return client, err
}
