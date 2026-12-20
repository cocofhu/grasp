package mcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp/internal/previewview"
	"github.com/cocofhu/grasp/internal/models"
	previewapi "github.com/cocofhu/grasp/internal/preview/api"
	previewexposeapi "github.com/cocofhu/grasp/internal/previewexpose/api"
	"github.com/cocofhu/grasp/internal/prompts"
)

const (
	loopbackHostLocalhost = "localhost"
)

const (
	PreviewKindPort = "port"
	PreviewKindURL  = "url"
)

// PreviewPort is the preview registration carried by MCP.
type PreviewPort = previewapi.PreviewPort

// PreviewStore persists one registration per session.
type PreviewStore interface {
	ReplacePreview(rec PreviewPort) error
	ActivePreview(sessionID string) (*PreviewPort, error)
}

// PreviewSandboxOps resolves session sandboxes and probes in-container HTTP ports.
type PreviewSandboxOps interface {
	SandboxForSession(sessionID string) (name string, ok bool)
	ProbeHTTPPort(ctx context.Context, sandboxName string, port int) bool
	// DetachedListener returns the pid serving port (0 when unknown / no-op)
	// once it no longer depends on the Agent's terminal, and
	// *AttachedListenerError while it does. It never restarts the listener.
	DetachedListener(ctx context.Context, sandboxName string, port int) (pid int, err error)
	// PreviewUpstream resolves the reachable base URL (http://host:port) for an
	// in-sandbox app port via the gateway, so the registration can persist an
	// upstream host for the proxy to dial.
	PreviewUpstream(ctx context.Context, sandboxName string, port int) (string, bool)
}

type AttachedListenerError = previewapi.AttachedListenerError

// previewDirectChecker is optionally implemented by PreviewSandboxOps.
type previewDirectChecker interface {
	DirectPreview(sessionID string) bool
}

// previewConnectionResolver is optionally implemented by PreviewSandboxOps to
// identify the owning gateway connection for a sandbox.
type previewConnectionResolver interface {
	PreviewConnection(sandboxName string) (connID string, ok bool)
}

// previewExposeKeyStore is optionally implemented by PreviewStore to look up a
// registration by its opaque inbound expose key.
type previewExposeKeyStore interface {
	PreviewByExposeKey(key string) (*PreviewPort, error)
}

// previewListenInspector is optionally implemented to report which local
// addresses hold port inside the sandbox, so an unreachable port can say why.
type previewListenInspector interface {
	ListenAddrs(ctx context.Context, sandboxName string, port int) ([]string, error)
}

// Probe retries cover an app that is still binding when the agent calls set_preview.
const previewProbeAttempts = 5

var previewProbeInterval = 500 * time.Millisecond

func probePreviewPort(ctx context.Context, ops PreviewSandboxOps, sandboxName string, port int) bool {
	return retryProbe(ctx, func() bool { return ops.ProbeHTTPPort(ctx, sandboxName, port) })
}

func retryProbe(ctx context.Context, probe func() bool) bool {
	for i := 0; i < previewProbeAttempts; i++ {
		if probe() {
			return true
		}
		if i == previewProbeAttempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(previewProbeInterval):
		}
	}
	return false
}

// previewUnreachableError tells the agent what to fix, using the in-sandbox
// listen addresses when ops can report them.
func previewUnreachableError(ctx context.Context, ops PreviewSandboxOps, sandboxName string, port int) error {
	insp, ok := ops.(previewListenInspector)
	if !ok {
		return prompts.NewError(prompts.McpPreviewUnreachable, prompts.Args{"Port": port})
	}
	addrs, err := insp.ListenAddrs(ctx, sandboxName, port)
	if err != nil {
		return prompts.NewError(prompts.McpPreviewUnreachable, prompts.Args{"Port": port})
	}
	if len(addrs) == 0 {
		return prompts.NewError(prompts.McpPreviewNotListening, prompts.Args{"Port": port})
	}
	list := strings.Join(addrs, ", ")
	if allLoopback(addrs) {
		return prompts.NewError(prompts.McpPreviewLoopbackOnly, prompts.Args{"Port": port, "Addresses": list})
	}
	if _, ok := ops.PreviewUpstream(ctx, sandboxName, port); !ok {
		return prompts.NewError(prompts.McpPreviewNoMapping, prompts.Args{"Port": port, "Addresses": list})
	}
	return prompts.NewError(prompts.McpPreviewNoResponse, prompts.Args{"Port": port, "Addresses": list})
}

func allLoopback(addrs []string) bool {
	for _, a := range addrs {
		host := a
		if h, _, err := net.SplitHostPort(a); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		if i := strings.IndexByte(host, '%'); i >= 0 {
			host = host[:i]
		}
		ip := net.ParseIP(host)
		if host != loopbackHostLocalhost && (ip == nil || !ip.IsLoopback()) {
			return false
		}
	}
	return true
}

var reservedPreviewPorts = map[int]bool{22: true, 5900: true, 6080: true, 8744: true, 8765: true, 9222: true, 17980: true}

// Desktop-image services (launcher 6091, Blender MCP add-on 6092, …) only
// take ports from this loopback range, so the whole range is refused.
const (
	reservedDesktopPortMin = 6090
	reservedDesktopPortMax = 6099
)

func previewPortReserved(port int) bool {
	return reservedPreviewPorts[port] || (port >= reservedDesktopPortMin && port <= reservedDesktopPortMax)
}

func reservedPreviewPortError(port int) error {
	return prompts.NewError(prompts.McpPreviewReservedPort, prompts.Args{"Port": port})
}

// PreviewDesktop optionally puts a registered app port on the sandbox desktop
// (the VNC screen the Agent's browser also drives) after set_preview.
type PreviewDesktop interface {
	ShowPreviewOnDesktop(sandboxName string, port int)
}

// ValidatePreviewURL checks an absolute http/https URL (authority may include a port).
func ValidatePreviewURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("url is required")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("invalid url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != httpSchemeHTTP && scheme != httpSchemeHTTPS {
		return "", fmt.Errorf("url scheme must be http or https")
	}
	if !u.IsAbs() || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("url must be an absolute http(s) address")
	}
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	return u.String(), nil
}

// SetPreviewBaseURL sets the browser-facing base URL used to build proxy links.
func (h *Host) SetPreviewBaseURL(base string) {
	h.mu.Lock()
	h.previewBase = strings.TrimRight(strings.TrimSpace(base), "/")
	h.mu.Unlock()
}

// SetPreviewExposePolicy wires the per-connection preview exposure policy.
func (h *Host) SetPreviewExposePolicy(p previewexposeapi.Selector) {
	h.mu.Lock()
	h.previewExpose = p
	h.mu.Unlock()
}

// SetPreviewStore wires DB persistence for preview ports.
func (h *Host) SetPreviewStore(s PreviewStore) { h.previewStore = s }

// SetPreviewSandboxOps wires sandbox lookup and health probes.
func (h *Host) SetPreviewSandboxOps(ops PreviewSandboxOps) { h.previewOps = ops }

func (h *Host) previewProxyURL(sessionID string, port int) string {
	return fmt.Sprintf("/preview/%s/%d/", sessionID, port)
}

// ActivePreview returns the active preview for a session.
func (h *Host) ActivePreview(sessionID string) (PreviewPort, bool) {
	raw, ok := h.activePreviewRaw(sessionID)
	if !ok {
		return PreviewPort{}, false
	}
	return h.annotatePreviewTransport(raw), true
}

func (h *Host) activePreviewRaw(sessionID string) (PreviewPort, bool) {
	h.mu.RLock()
	mem, hasMem := h.previewMem[sessionID]
	store := h.previewStore
	h.mu.RUnlock()
	if hasMem {
		return mem, true
	}
	if store == nil {
		return PreviewPort{}, false
	}
	stored, err := store.ActivePreview(sessionID)
	if err != nil {
		log.Warn().Err(err).Str("session_id", sessionID).
			Msg("load active preview from store failed")
		return PreviewPort{}, false
	}
	if stored == nil {
		return PreviewPort{}, false
	}
	return *stored, true
}

// PreviewByExposeKey looks up the active preview registration bound to key.
func (h *Host) PreviewByExposeKey(key string) (PreviewPort, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return PreviewPort{}, false
	}
	h.mu.RLock()
	store := h.previewStore
	for _, candidate := range h.previewMem {
		if candidate.ExposeKey == key {
			h.mu.RUnlock()
			return h.annotatePreviewTransport(candidate), true
		}
	}
	h.mu.RUnlock()
	keyStore, ok := store.(previewExposeKeyStore)
	if !ok || keyStore == nil {
		return PreviewPort{}, false
	}
	stored, err := keyStore.PreviewByExposeKey(key)
	if err != nil {
		log.Warn().Err(err).Msg("load preview by expose key failed")
		return PreviewPort{}, false
	}
	if stored == nil {
		return PreviewPort{}, false
	}
	return h.annotatePreviewTransport(*stored), true
}

func (h *Host) replacePreviewMem(rec PreviewPort) {
	if h.previewMem == nil {
		h.previewMem = map[string]PreviewPort{}
	}
	h.previewMem[rec.SessionID] = rec
}

// PreviewRegistration is what a healthy set_preview(port) registered.
type PreviewRegistration struct {
	ProxyURL string
	// PublicURL is a registered preview origin for a reviewer.
	PublicURL string
	// Picked identifies pages served by the platform picker.
	Picked bool
	// Note explains why PublicURL has no pick script, when Agent can fix it.
	Note string
}

// previewPortResult is the set_preview(port) reply: the reviewer's entry and
// the desktop address are different on purpose, so name both.
func previewPortResult(l lang.Tag, port int, reg PreviewRegistration) string {
	var b strings.Builder
	b.WriteString(prompts.Text(l, prompts.McpPreviewOk, nil))
	if reg.PublicURL != "" {
		b.WriteString(prompts.Text(l, prompts.McpPreviewPublicURL, prompts.Args{"URL": reg.PublicURL}))
		if reg.Picked {
			b.WriteString(prompts.Text(l, prompts.McpPreviewPicked, nil))
		}
	}
	b.WriteString(prompts.Text(l, prompts.McpPreviewDesktop, prompts.Args{"Port": port}))
	b.WriteString(prompts.Text(l, prompts.McpPreviewProxyURL, prompts.Args{"URL": reg.ProxyURL}))
	if reg.Note != "" {
		b.WriteString(prompts.Text(l, prompts.McpPreviewNote, nil))
		b.WriteString(reg.Note)
	}
	return b.String()
}

type previewLock struct {
	mu    sync.Mutex
	users int // Holders and waiters, protected by Host.mu.
}

func (h *Host) lockPreviewKey(key string) func() {
	h.mu.Lock()
	if h.previewLocks == nil {
		h.previewLocks = make(map[string]*previewLock)
	}
	l := h.previewLocks[key]
	if l == nil {
		l = &previewLock{}
		h.previewLocks[key] = l
	}
	l.users++
	h.mu.Unlock()

	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		h.mu.Lock()
		l.users--
		if l.users == 0 {
			delete(h.previewLocks, key)
		}
		h.mu.Unlock()
	}
}

func (h *Host) setPreviewPort(sessionID string, port int, label string) (PreviewRegistration, error) {
	if port <= 0 || port > 65535 {
		return PreviewRegistration{}, fmt.Errorf("port must be 1-65535")
	}
	if previewPortReserved(port) {
		return PreviewRegistration{}, reservedPreviewPortError(port)
	}
	h.mu.RLock()
	ops := h.previewOps
	h.mu.RUnlock()
	sandboxName := ""
	if ops != nil {
		if name, ok := ops.SandboxForSession(sessionID); ok {
			sandboxName = name
		}
	}
	if ops == nil || sandboxName == "" {
		return PreviewRegistration{}, prompts.NewError(prompts.McpPreviewSandboxNotReady, nil)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	defer h.lockPreviewKey("session:" + sessionID)()
	defer h.lockPreviewKey("sandbox:" + sandboxName)()

	// Probe first: an unreachable port says why before the detach check.
	if !probePreviewPort(ctx, ops, sandboxName, port) {
		return PreviewRegistration{}, previewUnreachableError(ctx, ops, sandboxName, port)
	}
	keepalivePID, err := h.detachedPreview(ctx, ops, sessionID, sandboxName, port)
	if err != nil {
		return PreviewRegistration{}, err
	}
	host := ""
	if base, ok := ops.PreviewUpstream(ctx, sandboxName, port); ok && base != "" {
		host = base
	}
	reg, err := h.savePreviewPort(ctx, ops, sessionID, sandboxName, port, label, host, keepalivePID)
	if err != nil {
		return PreviewRegistration{}, err
	}
	return reg, nil
}

func (h *Host) detachedPreview(ctx context.Context, ops PreviewSandboxOps, sessionID, sandboxName string, port int) (int, error) {
	pid, err := ops.DetachedListener(ctx, sandboxName, port)
	if err == nil {
		return pid, nil
	}
	var attached *AttachedListenerError
	if errors.As(err, &attached) {
		log.Info().Str("session_id", sessionID).Int("port", port).Int("pid", attached.PID).
			Msg("preview listener still attached to the agent terminal")
		return 0, err
	}
	log.Warn().Err(err).Str("session_id", sessionID).
		Int("port", port).Msg("preview listener check failed")
	return 0, prompts.NewError(prompts.McpPreviewDetachUnknown, prompts.Args{"Port": port, "Err": err})
}

func (h *Host) savePreviewPort(ctx context.Context, ops PreviewSandboxOps, sessionID, sandboxName string, port int, label, host string, keepalivePID int) (PreviewRegistration, error) {
	h.mu.RLock()
	store := h.previewStore
	h.mu.RUnlock()

	previous, found := h.activePreviewRaw(sessionID)
	exp := h.previewExposer(ctx, sandboxName)
	strategy := previewview.StrategyName(exp)
	target := previewexposeapi.Target{Upstream: host}

	binding := previewexposeapi.Binding{Strategy: previewexposeapi.None}
	reused := false
	if found && previous.SandboxName == sandboxName && previous.Port == port &&
		previous.ExposeStrategy == strategy && previous.ExposeKey != "" {
		binding = previewexposeapi.Binding{Strategy: previewexposeapi.Name(previous.ExposeStrategy), Key: previous.ExposeKey}
		reused = true
	}
	var bindNote string
	if exp != nil && !reused {
		var err error
		binding, err = exp.Bind(ctx, target)
		if err != nil {
			log.Warn().Err(err).Str("session_id", sessionID).
				Str("sandbox", sandboxName).Str("strategy", strategy).
				Msg("preview expose bind failed; degrading to none")
			binding = previewexposeapi.Binding{Strategy: previewexposeapi.None}
			bindNote = h.text(sessionID, prompts.McpPreviewBindDegraded, nil)
		}
	}

	proxyURL := h.previewProxyURL(sessionID, port)
	rec := PreviewPort{
		SessionID: sessionID, Kind: models.PreviewPortKindPort,
		Port: port, Label: strings.TrimSpace(label),
		ProxyURL: proxyURL, SandboxName: sandboxName, Host: host,
		ExposeStrategy: string(binding.Strategy), ExposeKey: binding.Key, Healthy: true,
		KeepalivePID: keepalivePID, RegisteredAt: time.Now(),
	}
	if store != nil {
		if err := store.ReplacePreview(rec); err != nil {
			return PreviewRegistration{}, err
		}
	}
	h.mu.Lock()
	h.replacePreviewMem(rec)
	h.mu.Unlock()

	// An isolated subdomain adds a new-tab link; the VNC desktop shows the app either way.
	if desk, ok := ops.(PreviewDesktop); ok {
		desk.ShowPreviewOnDesktop(sandboxName, port)
	}
	reg := PreviewRegistration{ProxyURL: proxyURL, Note: bindNote}
	if h.previewDirect(sessionID) {
		reg.PublicURL = previewview.RecordURL(ctx, exp, target, binding)
		reg.Picked = reg.PublicURL != ""
	}
	return reg, nil
}

func (h *Host) setPreviewURL(sessionID, rawURL, label string) (string, error) {
	normalized, err := ValidatePreviewURL(rawURL)
	if err != nil {
		return "", err
	}
	defer h.lockPreviewKey("session:" + sessionID)()
	h.mu.RLock()
	ops := h.previewOps
	h.mu.RUnlock()
	sandboxName := ""
	if ops != nil {
		if name, ok := ops.SandboxForSession(sessionID); ok {
			sandboxName = name
		}
	}
	if sandboxName != "" {
		defer h.lockPreviewKey("sandbox:" + sandboxName)()
	}
	h.mu.RLock()
	store := h.previewStore
	h.mu.RUnlock()
	rec := PreviewPort{
		SessionID: sessionID, Kind: models.PreviewPortKindURL,
		SandboxName: sandboxName,
		URL:         normalized, Label: strings.TrimSpace(label),
		Healthy: true, RegisteredAt: time.Now(),
	}
	if store != nil {
		if err := store.ReplacePreview(rec); err != nil {
			return "", err
		}
	}
	h.mu.Lock()
	h.replacePreviewMem(rec)
	h.mu.Unlock()
	return normalized, nil
}

func parsePreviewPort(v any) (int, error) {
	switch t := v.(type) {
	case float64:
		return int(t), nil
	case int:
		return t, nil
	case int64:
		return int(t), nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		if err != nil {
			return 0, fmt.Errorf("invalid port")
		}
		return n, nil
	default:
		return 0, fmt.Errorf("port is required")
	}
}

func (h *Host) previewDirect(sessionID string) bool {
	h.mu.RLock()
	ops := h.previewOps
	h.mu.RUnlock()
	c, ok := ops.(previewDirectChecker)
	return ok && c.DirectPreview(sessionID)
}

func (h *Host) previewExposer(ctx context.Context, sandboxName string) previewexposeapi.Exposer {
	h.mu.RLock()
	policy := h.previewExpose
	ops := h.previewOps
	h.mu.RUnlock()
	res, ok := ops.(previewConnectionResolver)
	if !ok || strings.TrimSpace(sandboxName) == "" {
		return nil
	}
	connID, known := res.PreviewConnection(sandboxName)
	if policy == nil {
		return nil
	}
	return policy.For(ctx, connID, known)
}

func (h *Host) annotatePreviewTransport(p PreviewPort) PreviewPort {
	// Only the current authorization and policy may supply a direct URL.
	p.Mode, p.DirectURL = PreviewModeUnset, ""
	if !h.previewDirect(p.SessionID) {
		return p
	}
	p.Mode = PreviewModeDirect
	ctx := context.Background()
	exp := h.previewExposer(ctx, p.SandboxName)
	binding := previewexposeapi.Binding{Strategy: previewexposeapi.Name(p.ExposeStrategy), Key: p.ExposeKey}
	p.DirectURL = previewview.RecordURL(ctx, exp, previewexposeapi.Target{Upstream: p.Host}, binding)
	return p
}
