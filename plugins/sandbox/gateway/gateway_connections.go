package gateway

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/cocofhu/grasp/plugins/sandbox/settings"
)

const gatewayIDPrefix = "gw_"
const gatewayBindingLabel = "grasp.gateway.id"

type GatewayInfo struct {
	Version      int    `json:"version"`
	Driver       string `json:"driver"`
	DefaultImage string `json:"defaultImage"`
	Profiles     map[string]struct {
		Image string `json:"image"`
	} `json:"profiles"`
	Capabilities struct {
		StopMode        string `json:"stopMode"`
		DiskMode        string `json:"diskMode"`
		GuardedFileStop bool   `json:"guardedFileStop"`
	} `json:"capabilities"`
}

// NewConfiguredGatewayClient routes creates through one named connection.
// Stored sandbox IDs retain their connection when the default changes.
func NewConfiguredGatewayClient(cfg settings.SandboxConfig) (*GatewayClient, error) {
	if err := cfg.ValidateRunners(); err != nil {
		return nil, err
	}
	clients := make(map[string]*GatewayClient, len(cfg.Runners))
	for _, entry := range cfg.Runners {
		child, err := configuredConnection(entry, clients)
		if err != nil {
			return nil, err
		}
		clients[entry.ID] = child
	}
	selected := cfg.DefaultRunner
	if len(cfg.Runners) == 1 {
		selected = cfg.Runners[0].ID
	}
	g := clients[selected]
	g.runners = clients
	for _, client := range g.connections() {
		client.bridge = newGatewayBridge(client)
		client.services = client
		client.bridge.wg.Add(1)
		go client.bridge.reconcile()
	}
	return g, nil
}

func configuredConnection(entry settings.RunnerConfig, clients map[string]*GatewayClient) (*GatewayClient, error) {
	key := entry.APIKey
	if entry.APIKeyEnv != "" {
		key = os.Getenv(entry.APIKeyEnv)
		if strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("sandbox gateway %q API key environment variable is empty", entry.ID)
		}
	}
	if strings.ContainsAny(key, "\r\n") {
		return nil, fmt.Errorf("sandbox gateway %q API key is not a valid header value", entry.ID)
	}
	child := &GatewayClient{id: entry.ID, apiKey: key, profile: entry.Profile, http: &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if err := child.configureRunner(clients); err != nil {
		return nil, err
	}
	return child, nil
}

func (g *GatewayClient) connections() []*GatewayClient {
	clients := make([]*GatewayClient, 0, len(g.runners))
	ids := make([]string, 0, len(g.runners))
	for id := range g.runners {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		clients = append(clients, g.runners[id])
	}
	return clients
}

func (g *GatewayClient) Close() error {
	for _, client := range g.connections() {
		if client.bridge != nil {
			client.bridge.close()
		}
		client.http.CloseIdleConnections()
		if client.control != nil {
			client.control.Close()
			client.guests.Close()
		}
	}
	g.connectionTimers.Stop()
	return nil
}

func qualifiedGatewayID(gatewayID, nativeID string) string {
	return gatewayIDPrefix + gatewayID + "_" + base64.RawURLEncoding.EncodeToString([]byte(nativeID))
}

func splitGatewayID(id string) (string, string, error) {
	if !strings.HasPrefix(id, gatewayIDPrefix) {
		return "", "", errors.New("sandbox ID requires a gateway binding")
	}
	name, encoded, ok := strings.Cut(strings.TrimPrefix(id, gatewayIDPrefix), "_")
	native, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if !ok || err != nil || len(native) == 0 || qualifiedGatewayID(name, string(native)) != id || strings.ContainsAny(string(native), "/\\?#") || string(native) == "." || string(native) == ".." {
		return "", "", errors.New("invalid sandbox gateway binding")
	}
	return name, string(native), nil
}

func (g *GatewayClient) resolveID(id string) (*GatewayClient, string, error) {
	name, native, err := splitGatewayID(id)
	if err != nil {
		return nil, "", err
	}
	client, ok := g.runners[name]
	if !ok {
		return nil, "", fmt.Errorf("sandbox gateway %q is not configured; retain its connection until its sandboxes are retired", name)
	}
	return client, native, nil
}

func (g *GatewayClient) routePath(path string) (*GatewayClient, string, error) {
	const prefix = "/api/v1/sandboxes/"
	if !strings.HasPrefix(path, prefix) {
		return g, path, nil
	}
	segment, suffix, _ := strings.Cut(strings.TrimPrefix(path, prefix), "/")
	if strings.Contains(segment, "?") {
		segment, suffix, _ = strings.Cut(segment, "?")
		suffix = "?" + suffix
	} else if suffix != "" {
		suffix = "/" + suffix
	}
	id, err := url.PathUnescape(segment)
	if err != nil {
		return nil, "", err
	}
	client, native, err := g.resolveID(id)
	if err != nil {
		return nil, "", err
	}
	return client, prefix + url.PathEscape(native) + suffix, nil
}

func (g *GatewayClient) prepareCreate(ctx context.Context, req *GWCreateRequest) error {
	if g.profile != "" {
		info, err := g.capabilities(ctx)
		if err != nil {
			return err
		}
		if info.Version != 2 || info.Profiles[g.profile].Image == "" {
			return fmt.Errorf("gateway does not declare environment profile %q", g.profile)
		}
	}
	if g.profile != "" {
		// Agent backend selection remains in env, independent of the profile.
		req.Profile = g.profile
	}
	labels := make(map[string]string, len(req.Labels)+1)
	maps.Copy(labels, req.Labels)
	labels[gatewayBindingLabel] = g.id
	req.Labels = labels
	return nil
}

// Capabilities describes the environment new sandboxes get from the gateway
// that receives creates. The image is owned and resolved by that gateway.
func (g *GatewayClient) Capabilities(ctx context.Context) (*GatewayInfo, error) {
	return g.capabilities(ctx)
}

func (g *GatewayClient) capabilities(ctx context.Context) (*GatewayInfo, error) {
	var info GatewayInfo
	err := g.requestControl(ctx, http.MethodGet, "/api/v1/capabilities", nil, &info)
	if err != nil {
		return nil, err
	}
	g.rememberDriver(info.Driver)
	return &info, nil
}

// Describe verifies the allocation without opening any TCP listeners.
func (g *GatewayClient) describe(sb *GWSandbox) error {
	nativeID := sb.ID
	if nativeID == "" || strings.ContainsAny(nativeID, "/\\?#") || nativeID == "." || nativeID == ".." {
		return errors.New("invalid Runner sandbox ID")
	}
	sb.ID = qualifiedGatewayID(g.id, nativeID)
	if g.guests == nil {
		return nil
	}
	return g.observeRuntime(sb)
}

func (g *GatewayClient) adaptSandbox(sb *GWSandbox, endpoints bool) (*GWSandbox, error) {
	nativeID := sb.ID
	if err := g.describe(sb); err != nil {
		return nil, err
	}
	if !endpoints {
		return sb, nil
	}
	return g.services.Resolve(sb, nativeID)
}

// ConnectionID returns the owning gateway connection ID for sandbox id
// as recorded at creation.
// Invalid or removed bindings return an error so callers fail closed.
func (g *GatewayClient) ConnectionID(id string) (string, error) {
	client, _, err := g.resolveID(id)
	if err != nil {
		return "", err
	}
	return client.id, nil
}

// WaitTransportReady starts reconciliation as soon as any configured pool
// can answer. Creation remains pinned to the configured default.
func (g *GatewayClient) WaitTransportReady(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ready := make(chan struct{}, 1)
	for _, client := range g.connections() {
		go func() {
			for ctx.Err() == nil {
				if client.waitPeer(ctx) == nil {
					select {
					case ready <- struct{}{}:
					default:
					}
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
			}
		}()
	}
	select {
	case <-ctx.Done():
		return fmt.Errorf("no runner ready: %w", ctx.Err())
	case <-ready:
		return nil
	}
}

// CanCreate avoids reserving capacity when the default pool is known offline.
func (g *GatewayClient) CanCreate() bool {
	return g.direct || g.control == nil || g.control.Connected(g.id)
}
