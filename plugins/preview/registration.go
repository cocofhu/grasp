package preview

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/kernel/i18n"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewapi "github.com/cocofhu/grasp/plugins/preview/api"
	"github.com/cocofhu/grasp/plugins/preview/internal/origin"
	previewmsg "github.com/cocofhu/grasp/plugins/preview/messages"
)

// Probe retries cover an app that is still binding when the agent calls set_preview.
const previewProbeAttempts = 5

var previewProbeInterval = 500 * time.Millisecond

func (s *Service) probePreviewPort(ctx context.Context, sandboxName string, port int) bool {
	for i := range previewProbeAttempts {
		if s.ProbeHTTPPort(ctx, sandboxName, port) {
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

// Diagnose an unreachable port using the addresses inside the sandbox.
func (s *Service) previewUnreachableError(ctx context.Context, sandboxName string, port int) error {
	addrs, err := s.ListenAddrs(ctx, sandboxName, port)
	if err != nil {
		return i18n.NewError(previewmsg.PreviewUnreachable, i18n.Args{"Port": port})
	}
	if len(addrs) == 0 {
		return i18n.NewError(previewmsg.PreviewNotListening, i18n.Args{"Port": port})
	}
	list := strings.Join(addrs, ", ")
	if _, ok := s.application(ctx, sandboxName, port); !ok {
		return i18n.NewError(previewmsg.PreviewRuntimeUnavailable, i18n.Args{"Port": port, "Addresses": list})
	}
	return i18n.NewError(previewmsg.PreviewNoResponse, i18n.Args{"Port": port, "Addresses": list})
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

// validatePreviewURL checks an absolute http/https URL (authority may include a port).
func validatePreviewURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("url is required")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("invalid url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if !origin.HTTPScheme(scheme).Valid() {
		return "", fmt.Errorf("url scheme must be http or https")
	}
	if !u.IsAbs() || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("url must be an absolute http(s) address")
	}
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	return u.String(), nil
}

// The optional display can stop without closing the registration service.
func (s *Service) bindDesktop(desktop previewapi.Desktop) (func(), error) {
	if s == nil {
		return nil, errors.New("preview is not open")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.desktop != nil {
		return nil, errors.New("preview desktop already bound")
	}
	s.desktop = desktop
	return sync.OnceFunc(func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.desktop = nil
	}), nil
}

// portRegistration is what a healthy set_preview(port) registered.
type portRegistration struct {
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
func previewPortResult(l i18n.Tag, reg portRegistration) string {
	var b strings.Builder
	b.WriteString(i18n.Text(l, previewmsg.PreviewOk, nil))
	if reg.PublicURL != "" {
		b.WriteString(i18n.Text(l, previewmsg.PreviewPublicURL, i18n.Args{"URL": reg.PublicURL}))
		if reg.Picked {
			b.WriteString(i18n.Text(l, previewmsg.PreviewPicked, nil))
		}
	}
	if reg.DesktopURL != "" {
		b.WriteString(i18n.Text(l, previewmsg.PreviewDesktop, i18n.Args{"URL": reg.DesktopURL}))
	}
	b.WriteString(i18n.Text(l, previewmsg.PreviewProxyURL, i18n.Args{"URL": reg.ProxyURL}))
	if reg.Note != "" {
		b.WriteString(i18n.Text(l, previewmsg.PreviewNote, nil))
		b.WriteString(reg.Note)
	}
	return b.String()
}

type previewLock struct {
	mu    sync.Mutex
	users int // Holders and waiters, protected by Service.mu.
}

func (s *Service) lockPreviewKey(key string) func() {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = make(map[string]*previewLock)
	}
	l := s.locks[key]
	if l == nil {
		l = &previewLock{}
		s.locks[key] = l
	}
	l.users++
	s.mu.Unlock()

	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		s.mu.Lock()
		l.users--
		if l.users == 0 {
			delete(s.locks, key)
		}
		s.mu.Unlock()
	}
}

func (s *Service) setPreviewPort(ctx context.Context, sessionID string, port int, label, path string) (portRegistration, error) {
	if port <= 0 || port > 65535 {
		return portRegistration{}, fmt.Errorf("port must be 1-65535")
	}
	if previewPortReserved(port) {
		return portRegistration{}, i18n.NewError(previewmsg.PreviewReservedPort, i18n.Args{"Port": port})
	}
	sandboxName, ok := s.SandboxForSession(sessionID)
	if !ok || sandboxName == "" {
		return portRegistration{}, i18n.NewError(previewmsg.PreviewSandboxNotReady, nil)
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	defer s.lockPreviewKey("session:" + sessionID)()
	defer s.lockPreviewKey("sandbox:" + sandboxName)()

	if err := ctx.Err(); err != nil {
		return portRegistration{}, err
	}
	// Probe first: an unreachable port says why before the detach check.
	if !s.probePreviewPort(ctx, sandboxName, port) {
		return portRegistration{}, s.previewUnreachableError(ctx, sandboxName, port)
	}
	keepalivePID, err := s.detachedPreview(ctx, sessionID, sandboxName, port)
	if err != nil {
		return portRegistration{}, err
	}
	if err := ctx.Err(); err != nil {
		return portRegistration{}, err
	}
	return s.savePreviewPort(ctx, previewtypes.PreviewPort{
		SessionID: sessionID, Kind: previewtypes.PreviewPortKindPort, Port: port, Label: strings.TrimSpace(label),
		SandboxName: sandboxName, Healthy: true, KeepalivePID: keepalivePID, RegisteredAt: time.Now(),
	}, path)
}

func (s *Service) detachedPreview(ctx context.Context, sessionID, sandboxName string, port int) (int, error) {
	pid, err := s.DetachedListener(ctx, sandboxName, port)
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
	return 0, i18n.NewError(previewmsg.PreviewDetachUnknown, i18n.Args{"Port": port, "Err": err})
}

func (s *Service) savePreviewPort(ctx context.Context, rec previewtypes.PreviewPort, path string) (portRegistration, error) {
	previous, err := s.findPreview(s.db.WithContext(ctx).Where("session_id = ?", rec.SessionID))
	if err != nil {
		return portRegistration{}, err
	}
	var prior previewtypes.PreviewPort
	if previous != nil {
		prior = *previous
	}
	addresses := s.addressesFor(rec.SandboxName)
	entry, degraded, err := addresses.Bind(ctx, &rec, prior, path)
	if err != nil {
		return portRegistration{}, err
	}
	if err := s.ReplacePreview(ctx, rec); err != nil {
		return portRegistration{}, err
	}
	reg := portRegistration{ProxyURL: rec.ProxyURL}
	if degraded {
		reg.Note = i18n.Text(i18n.EN, previewmsg.PreviewBindDegraded, nil)
	}
	s.mu.Lock()
	desk := s.desktop
	s.mu.Unlock()
	// A shared chat opens its own authenticated frame. Do not navigate the
	// project desktop while another member or chat may be using its browser.
	if desk != nil && !message.IsProjectChat(rec.SessionID) {
		reg.DesktopURL = fmt.Sprintf("http://127.0.0.1:%d%s", rec.Port, entry)
		desk.ShowPreviewOnDesktop(rec.SandboxName, rec.Port, entry)
	}
	if s.DirectPreview(rec.SessionID) {
		reg.PublicURL = addresses.DirectURL(ctx, rec)
		reg.Picked = reg.PublicURL != ""
	}
	return reg, nil
}

func (s *Service) setPreviewURL(ctx context.Context, sessionID, rawURL, label string) (string, error) {
	normalized, err := validatePreviewURL(rawURL)
	if err != nil {
		return "", err
	}
	defer s.lockPreviewKey("session:" + sessionID)()
	sandboxName, _ := s.SandboxForSession(sessionID)
	if sandboxName != "" {
		defer s.lockPreviewKey("sandbox:" + sandboxName)()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	rec := previewtypes.PreviewPort{
		SessionID: sessionID, Kind: previewtypes.PreviewPortKindURL,
		SandboxName: sandboxName,
		URL:         normalized, Label: strings.TrimSpace(label),
		Healthy: true, RegisteredAt: time.Now(),
	}
	if err := s.ReplacePreview(ctx, rec); err != nil {
		return "", err
	}
	return normalized, nil
}
