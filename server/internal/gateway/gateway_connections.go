package gateway

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/config"
	"github.com/cocofhu/grasp/internal/previewexpose"
)

const gatewayIDPrefix = "gw_"
const gatewayBindingLabel = "grasp.gateway.id"

type GatewayInfo struct {
	Version      int            `json:"version"`
	Driver       string         `json:"driver"`
	Transport    string         `json:"transport"`
	DefaultImage string         `json:"defaultImage"`
	Ports        map[string]int `json:"ports"`
	Profiles     map[string]struct {
		Image string `json:"image"`
	} `json:"profiles"`
	Capabilities struct {
		StopMode string `json:"stopMode"`
		DiskMode string `json:"diskMode"`
	} `json:"capabilities"`
}

// NewConfiguredGatewayClient routes creates through one named connection.
// Stored sandbox IDs retain their connection when the default changes.
func NewConfiguredGatewayClient(cfg config.SandboxConfig) (*GatewayClient, error) {
	if err := cfg.ValidateGateways(); err != nil {
		return nil, err
	}
	clients := make(map[string]*GatewayClient, len(cfg.Gateways))
	for _, entry := range cfg.Gateways {
		child, err := configuredConnection(entry, clients)
		if err != nil {
			return nil, err
		}
		clients[entry.ID] = child
	}
	selected := cfg.DefaultGateway
	if len(cfg.Gateways) == 1 {
		selected = cfg.Gateways[0].ID
	}
	g := clients[selected]
	g.gateways = clients
	for _, client := range g.connections() {
		if client.transport == previewexpose.TransportGateway || client.profile != "" {
			client.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		}
		if client.transport == previewexpose.TransportGateway || client.control != nil {
			client.bridge = newGatewayBridge(client, &g.connectionTimers.ticks)
		}
	}
	return g, nil
}

func configuredConnection(entry config.GatewayConnectionConfig, clients map[string]*GatewayClient) (*GatewayClient, error) {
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
	child := newConnection(entry.URL, key)
	child.id, child.transport, child.profile = entry.ID, entry.Transport, entry.Profile
	if child.transport == previewexpose.TransportUnset {
		child.transport = previewexpose.TransportGateway
	}
	if entry.Transport == previewexpose.TransportRunner {
		if err := child.configureRunner(clients); err != nil {
			return nil, err
		}
	}
	return child, nil
}

func (g *GatewayClient) connections() []*GatewayClient {
	clients := make([]*GatewayClient, 0, len(g.gateways))
	ids := make([]string, 0, len(g.gateways))
	for id := range g.gateways {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		clients = append(clients, g.gateways[id])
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

func (g *GatewayClient) resolveID(id string) (*GatewayClient, string, error) {
	if !strings.HasPrefix(id, gatewayIDPrefix) {
		return nil, "", errors.New("sandbox ID requires a gateway binding")
	}
	name, encoded, ok := strings.Cut(strings.TrimPrefix(id, gatewayIDPrefix), "_")
	native, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if !ok || err != nil || len(native) == 0 || qualifiedGatewayID(name, string(native)) != id || strings.ContainsAny(string(native), "/\\?#") || string(native) == "." || string(native) == ".." {
		return nil, "", errors.New("invalid sandbox gateway binding")
	}
	client, ok := g.gateways[name]
	if !ok {
		return nil, "", fmt.Errorf("sandbox gateway %q is not configured; retain its connection until its sandboxes are retired", name)
	}
	return client, string(native), nil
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
	if g.bridge != nil && g.control == nil {
		info, err := g.bridge.info(ctx)
		if err != nil {
			return err
		}
		if g.profile != "" && info.Profiles[g.profile].Image == "" {
			return fmt.Errorf("gateway does not declare environment profile %q", g.profile)
		}
	} else if g.profile != "" {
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
	for k, v := range req.Labels {
		labels[k] = v
	}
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
	err := g.doDirect(ctx, http.MethodGet, "/api/v1/capabilities", nil, &info)
	if err != nil {
		return nil, err
	}
	g.rememberDriver(info.Driver)
	return &info, nil
}

func (g *GatewayClient) adaptSandbox(ctx context.Context, sb *GWSandbox) (*GWSandbox, error) {
	nativeID := sb.ID
	if nativeID == "" || strings.ContainsAny(nativeID, "/\\?#") || nativeID == "." || nativeID == ".." {
		return nil, errors.New("invalid gateway sandbox ID")
	}
	sb.ID = qualifiedGatewayID(g.id, nativeID)
	if g.guests != nil {
		return g.runtimeEndpoints(sb, nativeID)
	}
	if g.bridge == nil || len(sb.Endpoints) == 0 {
		return sb, nil
	}
	info, err := g.bridge.info(ctx)
	if err != nil {
		return nil, err
	}
	for key, addr := range sb.Endpoints {
		if addr == "" {
			continue
		}
		port, err := strconv.Atoi(key)
		if err != nil {
			port = info.Ports[key]
		}
		if port < 1 || port > 65535 {
			return nil, fmt.Errorf("gateway endpoint %q has no valid guest port", key)
		}
		local, err := g.bridge.endpoint(nativeID, port)
		if err != nil {
			return nil, err
		}
		sb.Endpoints[key] = local
	}
	return sb, nil
}

func (g *GatewayClient) listGateways(ctx context.Context, path string) ([]GWSandbox, error) {
	var result []GWSandbox
	for _, client := range g.connections() {
		var out struct {
			Sandboxes []GWSandbox `json:"sandboxes"`
		}
		if err := client.doDirect(ctx, http.MethodGet, path, nil, &out); err != nil {
			return nil, err // incomplete lists must never drive orphan cleanup
		}
		for i := range out.Sandboxes {
			sb := &out.Sandboxes[i]
			if binding := sb.Labels[gatewayBindingLabel]; binding != client.id {
				return nil, fmt.Errorf("sandbox has an invalid gateway binding %q", binding)
			}
			adapted, err := client.adaptSandbox(ctx, sb)
			if err != nil {
				return nil, err
			}
			result = append(result, *adapted)
		}
	}
	return result, nil
}

// UsesGatewayTransport allows persisted endpoint consumers to resolve fresh
// local listeners after restart rather than dialing a stale saved port.
func (g *GatewayClient) UsesGatewayTransport(id string) bool {
	client, _, err := g.resolveID(id)
	// An unavailable binding must fail closed instead of dialing a persisted
	// loopback port that may now belong to a different sandbox.
	return err != nil || client.bridge != nil || client.control != nil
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

func (g *GatewayClient) endpointForPort(ctx context.Context, id string, port int, fallback string) (string, error) {
	if port < 1 || port > 65535 {
		return "", errors.New("invalid sandbox guest port")
	}
	client, native, err := g.resolveID(id)
	if err != nil {
		return "", err
	}
	if client.bridge == nil || fallback == "" {
		return fallback, nil
	}
	if _, err := client.bridge.info(ctx); err != nil {
		return "", err
	}
	return client.bridge.endpoint(native, port)
}

// WaitTransportReady refuses old gateways instead of falling back to direct
// dialing with credentials. This runs before startup reconciliation.
func (g *GatewayClient) WaitTransportReady(ctx context.Context) error {
	for _, client := range g.connections() {
		if client.bridge == nil {
			continue
		}
		var lastErr error
		for {
			if err := client.waitPeer(ctx); err == nil {
				break
			} else {
				lastErr = err
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("sandbox gateway %q transport not ready (%v): %w", client.id, lastErr, ctx.Err())
			case <-time.After(time.Second):
			}
		}
	}
	return nil
}
