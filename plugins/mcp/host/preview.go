package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	mcpmsg "github.com/cocofhu/grasp/plugins/mcp/messages"
)

const (
	PreviewKindPort = "port"
	PreviewKindURL  = "url"
)

// PreviewPort is the preview registration carried by MCP.
type PreviewPort = previewtypes.PreviewPort

// PreviewStore persists one registration per session.
type PreviewStore interface {
	ReplacePreview(ctx context.Context, rec PreviewPort) error
	ActivePreview(sessionID string) (*PreviewPort, error)
}

// PreviewSandboxOps resolves session sandboxes and probes in-container HTTP ports.
type PreviewSandboxOps interface {
	SandboxForSession(sessionID string) (name string, ok bool)
	PreviewAddresses(sandboxName string) previewtypes.Addresses
	DirectPreview(sessionID string) bool
	ProbeHTTPPort(ctx context.Context, sandboxName string, port int) bool
	// DetachedListener returns the pid serving port (0 when unknown / no-op)
	// once it no longer depends on the Agent's terminal, and
	// *AttachedListenerError while it does. It never restarts the listener.
	DetachedListener(ctx context.Context, sandboxName string, port int) (pid int, err error)
	// PreviewUpstream distinguishes an unavailable runtime from an unresponsive app.
	PreviewUpstream(ctx context.Context, sandboxName string, port int) (string, bool)
}

type AttachedListenerError = previewtypes.AttachedListenerError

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
		return i18n.NewError(mcpmsg.McpPreviewUnreachable, i18n.Args{"Port": port})
	}
	addrs, err := insp.ListenAddrs(ctx, sandboxName, port)
	if err != nil {
		return i18n.NewError(mcpmsg.McpPreviewUnreachable, i18n.Args{"Port": port})
	}
	if len(addrs) == 0 {
		return i18n.NewError(mcpmsg.McpPreviewNotListening, i18n.Args{"Port": port})
	}
	list := strings.Join(addrs, ", ")
	if _, ok := ops.PreviewUpstream(ctx, sandboxName, port); !ok {
		return i18n.NewError(mcpmsg.McpPreviewRuntimeUnavailable, i18n.Args{"Port": port, "Addresses": list})
	}
	return i18n.NewError(mcpmsg.McpPreviewNoResponse, i18n.Args{"Port": port, "Addresses": list})
}

var reservedPreviewPorts = map[int]bool{22: true, 5900: true, 6080: true, 8744: true, 8765: true, 9222: true, 9223: true, 17980: true}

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
	return i18n.NewError(mcpmsg.McpPreviewReservedPort, i18n.Args{"Port": port})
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

// SetPreviewStore makes the shared store authoritative across controllers.
func (h *Host) SetPreviewStore(s PreviewStore) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.previewStore = s
	if s != nil {
		clear(h.previewMem)
	}
}

// SetPreviewSandboxOps wires sandbox lookup and health probes.
func (h *Host) SetPreviewSandboxOps(ops PreviewSandboxOps) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.previewOps = ops
}

// BindPreviewDesktop attaches the optional display independently of the app proxy.
func (h *Host) BindPreviewDesktop(desktop previewtypes.Desktop) (func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.previewDesktop != nil {
		return nil, errors.New("preview desktop already bound")
	}
	h.previewDesktop = desktop
	return sync.OnceFunc(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.previewDesktop = nil
	}), nil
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
	if store == nil {
		return mem, hasMem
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
	if store == nil {
		for _, candidate := range h.previewMem {
			if candidate.ExposeKey == key {
				h.mu.RUnlock()
				return h.annotatePreviewTransport(candidate), true
			}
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

// Never shadow a shared registration with a process-local copy.
func (h *Host) replacePreview(ctx context.Context, rec PreviewPort) error {
	h.mu.Lock()
	store := h.previewStore
	if store == nil {
		h.replacePreviewMem(rec)
	}
	h.mu.Unlock()
	if store == nil {
		return nil
	}
	return store.ReplacePreview(ctx, rec)
}

func (h *Host) replacePreviewMem(rec PreviewPort) {
	if h.previewMem == nil {
		h.previewMem = map[string]PreviewPort{}
	}
	h.previewMem[rec.SessionID] = rec
}

// PreviewRegistration is what a healthy set_preview(port) registered.
type PreviewRegistration struct {
	DesktopURL string
	ProxyURL   string
	// PublicURL is a registered preview entry for a reviewer.
	PublicURL string
	// Picked identifies pages served by the platform picker.
	Picked bool
	// Note explains why PublicURL has no pick script, when Agent can fix it.
	Note string
}

// previewPortResult is the set_preview(port) reply: the reviewer's entry and
// the desktop address are different on purpose, so name both.
func previewPortResult(l i18n.Tag, reg PreviewRegistration) string {
	var b strings.Builder
	b.WriteString(i18n.Text(l, mcpmsg.McpPreviewOk, nil))
	if reg.PublicURL != "" {
		b.WriteString(i18n.Text(l, mcpmsg.McpPreviewPublicURL, i18n.Args{"URL": reg.PublicURL}))
		if reg.Picked {
			b.WriteString(i18n.Text(l, mcpmsg.McpPreviewPicked, nil))
		}
	}
	if reg.DesktopURL != "" {
		b.WriteString(i18n.Text(l, mcpmsg.McpPreviewDesktop, i18n.Args{"URL": reg.DesktopURL}))
	}
	b.WriteString(i18n.Text(l, mcpmsg.McpPreviewProxyURL, i18n.Args{"URL": reg.ProxyURL}))
	if reg.Note != "" {
		b.WriteString(i18n.Text(l, mcpmsg.McpPreviewNote, nil))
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

func (h *Host) setPreviewPort(ctx context.Context, sessionID string, port int, label, path string) (PreviewRegistration, error) {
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
		return PreviewRegistration{}, i18n.NewError(mcpmsg.McpPreviewSandboxNotReady, nil)
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	defer h.lockPreviewKey("session:" + sessionID)()
	defer h.lockPreviewKey("sandbox:" + sandboxName)()

	if err := ctx.Err(); err != nil {
		return PreviewRegistration{}, err
	}
	// Probe first: an unreachable port says why before the detach check.
	if !probePreviewPort(ctx, ops, sandboxName, port) {
		return PreviewRegistration{}, previewUnreachableError(ctx, ops, sandboxName, port)
	}
	keepalivePID, err := h.detachedPreview(ctx, ops, sessionID, sandboxName, port)
	if err != nil {
		return PreviewRegistration{}, err
	}
	if err := ctx.Err(); err != nil {
		return PreviewRegistration{}, err
	}
	return h.savePreviewPort(ctx, ops, PreviewPort{
		SessionID: sessionID, Kind: previewtypes.PreviewPortKindPort, Port: port, Label: strings.TrimSpace(label),
		SandboxName: sandboxName, Healthy: true, KeepalivePID: keepalivePID, RegisteredAt: time.Now(),
	}, path)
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
	return 0, i18n.NewError(mcpmsg.McpPreviewDetachUnknown, i18n.Args{"Port": port, "Err": err})
}

func (h *Host) savePreviewPort(ctx context.Context, ops PreviewSandboxOps, rec PreviewPort, path string) (PreviewRegistration, error) {
	previous, _ := h.activePreviewRaw(rec.SessionID)
	addresses := ops.PreviewAddresses(rec.SandboxName)
	entry, degraded, err := addresses.Bind(ctx, &rec, previous, path)
	if err != nil {
		return PreviewRegistration{}, err
	}
	if err := h.replacePreview(ctx, rec); err != nil {
		return PreviewRegistration{}, err
	}
	reg := PreviewRegistration{ProxyURL: rec.ProxyURL}
	if degraded {
		reg.Note = toolPrompt(mcpmsg.McpPreviewBindDegraded, nil)
	}
	h.mu.RLock()
	desk := h.previewDesktop
	h.mu.RUnlock()
	if desk != nil {
		reg.DesktopURL = fmt.Sprintf("http://127.0.0.1:%d%s", rec.Port, entry)
		desk.ShowPreviewOnDesktop(rec.SandboxName, rec.Port, entry)
	}
	if ops.DirectPreview(rec.SessionID) {
		reg.PublicURL = addresses.DirectURL(ctx, rec)
		reg.Picked = reg.PublicURL != ""
	}
	return reg, nil
}

func (h *Host) setPreviewURL(ctx context.Context, sessionID, rawURL, label string) (string, error) {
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
	if err := ctx.Err(); err != nil {
		return "", err
	}
	rec := PreviewPort{
		SessionID: sessionID, Kind: previewtypes.PreviewPortKindURL,
		SandboxName: sandboxName,
		URL:         normalized, Label: strings.TrimSpace(label),
		Healthy: true, RegisteredAt: time.Now(),
	}
	if err := h.replacePreview(ctx, rec); err != nil {
		return "", err
	}
	return normalized, nil
}

func parsePreviewPort(v any) (int, error) {
	switch t := v.(type) {
	case json.Number:
		return toolapi.ExactJSONInt(t)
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

func (h *Host) annotatePreviewTransport(p PreviewPort) PreviewPort {
	// Only the current authorization and policy may supply a direct URL.
	p.Mode, p.DirectURL = PreviewModeUnset, ""
	h.mu.RLock()
	ops := h.previewOps
	h.mu.RUnlock()
	if ops != nil && ops.DirectPreview(p.SessionID) {
		p.Mode = PreviewModeDirect
		p.DirectURL = ops.PreviewAddresses(p.SandboxName).DirectURL(context.Background(), p)
	}
	return p
}
