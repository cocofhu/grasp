package browser

import (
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
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
)

const localhostName = "localhost"

var (
	// ErrCapacity is returned when the global tab cap is reached and no tab can
	// be evicted to make room.
	ErrCapacity = errors.New("preview capacity reached")
	// ErrInvalidMaxTabs is returned when SetMaxTabs is called with n < 1.
	ErrInvalidMaxTabs = errors.New("max tabs must be at least 1")
	// ErrInternalEndpointMissing indicates a missing or invalid named endpoint.
	ErrInternalEndpointMissing = errors.New("sandbox internal cdp/novnc endpoint missing")
)

// StatsSnapshot is a point-in-time view of the remote preview tab pool.
type StatsSnapshot struct {
	TabCount       int `json:"tabCount"`
	MaxTabs        int `json:"maxTabs"`
	ContainerCount int `json:"containerCount"`
}

// containerState is a cached CDP attachment to one sandbox's in-container
// Chromium (the sandbox owns its lifecycle; we only connect/disconnect).
type containerState struct {
	novncAddr string
	engine    Engine
}

// desktop is the one long-lived page a sandbox's VNC display shows. Viewers
// attach to it; it outlives them so reconnecting keeps the page state.
type desktop struct {
	page     Page
	owner    *Session
	lastSeen time.Time
}

// Service manages the desktop page inside each preview-capable sandbox and the
// viewer sessions attached to it. It dials each sandbox's in-container
// CDP/websockify; it never creates or destroys containers (the sandbox-gateway
// owns that). Safe for concurrent use.
type Service struct {
	sbx  Sandbox
	cfg  Config
	dial engineDialer

	readyProbe func(ctx context.Context, cdpAddr, novncAddr string) bool

	mu         sync.Mutex
	reg        *tabRegistry
	containers map[string]*containerState
	sessions   map[string]*Session
	desktops   map[string]*desktop

	ctx       context.Context
	cancel    context.CancelFunc
	workMu    sync.Mutex
	work      sync.WaitGroup
	startOnce sync.Once
	stopOnce  sync.Once
}

// New builds a desktop service backed by the gateway's internal endpoints.
func New(sbx Sandbox, cfg Config) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		sbx:        sbx,
		cfg:        cfg,
		dial:       dialRod,
		reg:        newTabRegistry(cfg.MaxTabs, cfg.MaxTabsPerContainer),
		containers: map[string]*containerState{},
		sessions:   map[string]*Session{},
		desktops:   map[string]*desktop{},
		ctx:        ctx,
		cancel:     cancel,
	}
	s.readyProbe = s.probeVNCReady
	return s
}

// Session is one viewer attached to a sandbox's desktop page.
type Session struct {
	ID        string
	container string
	page      Page
	view      *viewerPage
	svc       *Service
	done      chan struct{}
	reason    string
}

// Page is this viewer's handle on the desktop page. Pick callbacks set on it
// fire only while the viewer is attached, and closing it is a no-op.
func (se *Session) Page() Page { return se.view }

// Done is closed when the viewer is detached (by the client, idle sweep,
// supersede, or LRU eviction). Reason explains why.
func (se *Session) Done() <-chan struct{} { return se.done }

// Reason returns why the session ended ("closed" | "idle" | "evicted" |
// "superseded" | "desktop-closed").
func (se *Session) Reason() string { return se.reason }

// Touch marks the session active (defers idle reclamation).
func (se *Session) Touch() { se.svc.touch(se.ID) }

// Close detaches the viewer. The desktop page stays open.
func (se *Session) Close() { se.svc.CloseSession(se.ID) }

// viewerPage routes the shared page's pick callbacks to one viewer.
type viewerPage struct {
	Page
	mu         sync.Mutex
	onPick     func(Pick)
	onCanceled func()
	onFailed   func()
}

func (v *viewerPage) OnPick(cb func(Pick)) {
	v.mu.Lock()
	v.onPick = cb
	v.mu.Unlock()
}

func (v *viewerPage) OnInspectCanceled(cb func()) {
	v.mu.Lock()
	v.onCanceled = cb
	v.mu.Unlock()
}

func (v *viewerPage) OnDescribeFailed(cb func()) {
	v.mu.Lock()
	v.onFailed = cb
	v.mu.Unlock()
}

func (v *viewerPage) Close() error { return nil }

func (v *viewerPage) pick(p Pick) bool {
	v.mu.Lock()
	cb := v.onPick
	v.mu.Unlock()
	if cb == nil {
		return false
	}
	cb(p)
	return true
}

func (v *viewerPage) canceled() {
	v.mu.Lock()
	cb := v.onCanceled
	v.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (v *viewerPage) failed() {
	v.mu.Lock()
	cb := v.onFailed
	v.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// VNCWebSocketURL returns the container-local websockify endpoint for noVNC.
func (se *Session) VNCWebSocketURL() (string, error) {
	se.svc.mu.Lock()
	cs := se.svc.containers[se.container]
	se.svc.mu.Unlock()
	if cs == nil {
		return "", fmt.Errorf("vnc container %s missing", se.container)
	}
	return "ws://" + cs.novncAddr, nil
}

// AudioWebSocketURL returns the desktop sound stream on the sandbox's
// websockify port (grasp-desktop vnc-ws serves /audio beside RFB). It does
// not start the preview stack; viewers open it next to a live VNC session.
func (s *Service) AudioWebSocketURL(ctx context.Context, sandboxName, sandboxIP string) (string, error) {
	_, novncAddr, err := s.resolvePreviewEndpoints(ctx, sandboxName, sandboxIP)
	if err != nil {
		return "", err
	}
	return "ws://" + preferIPAddr(ctx, novncAddr) + "/audio", nil
}

func splitHostPort(addr string) (string, int) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return "", 0
	}
	port, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil || port == 0 {
		return "", 0
	}
	return host, int(port)
}

// resolvePreviewEndpoints requires both internal addresses before any probe or dial.
func (s *Service) resolvePreviewEndpoints(ctx context.Context, sandboxName, publishIP string) (string, string, error) {
	if err := s.ctx.Err(); err != nil {
		return "", "", err
	}
	if s.sbx == nil {
		return "", "", ErrInternalEndpointMissing
	}
	resolve := func(key string) (string, error) {
		raw, err := s.sbx.EndpointAddr(ctx, sandboxName, key)
		if err != nil {
			return "", fmt.Errorf("%w: %s: %w", ErrInternalEndpointMissing, key, err)
		}
		host, port := splitHostPort(strings.TrimSpace(raw))
		if host == "" {
			return "", fmt.Errorf("%w: invalid %s address", ErrInternalEndpointMissing, key)
		}
		// Local Docker publishes wildcard sockets on the gateway host.
		if host == "0.0.0.0" || host == "::" {
			host = "127.0.0.1"
		}
		if host == strings.TrimSpace(publishIP) && host != "127.0.0.1" && host != "::1" &&
			host != localhostName && !strings.HasSuffix(host, ".svc.cluster.local") {
			return "", fmt.Errorf("%w: %s points to the publish surface", ErrInternalEndpointMissing, key)
		}
		return net.JoinHostPort(host, strconv.Itoa(port)), nil
	}
	cdp, err := resolve("cdp")
	if err != nil {
		return "", "", err
	}
	novnc, err := resolve("novnc")
	if err != nil {
		return "", "", err
	}
	return cdp, novnc, nil
}

// lookupIPAddr resolves a hostname for CDP/noVNC dial. Overridable in tests.
var lookupIPAddr = func(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

// preferIPAddr rewrites hostnames (e.g. sbx-*.svc.cluster.local) to a dialable
// IP. Chrome DevTools rejects WebSocket upgrades whose Host is a DNS name
// ("not an IP address or localhost"); rod's ResolveURL keeps the dial host in
// the WS URL, so Grasp must dial by IP after CDP/noVNC ClusterIP isolation.
func preferIPAddr(ctx context.Context, addr string) string {
	host, port := splitHostPort(addr)
	if host == "" || port <= 0 {
		return addr
	}
	if net.ParseIP(host) != nil {
		return addr
	}
	ips, err := lookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		log.Warn().Str("addr", addr).Err(err).Msg("cdp/novnc DNS resolve failed; dialing hostname")
		return addr
	}
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return net.JoinHostPort(v4.String(), strconv.Itoa(port))
		}
	}
	return net.JoinHostPort(ips[0].String(), strconv.Itoa(port))
}

// SetReadyProbe overrides the CDP/websockify readiness check (tests / custom
// health logic). Passing nil restores the default probeVNCReady.
func (s *Service) SetReadyProbe(fn func(ctx context.Context, cdpAddr, novncAddr string) bool) {
	if fn == nil {
		s.readyProbe = s.probeVNCReady
		return
	}
	s.readyProbe = fn
}

// Admission and shutdown share a lock separate from the page lock. A slow
// desktop must never hold up set_preview or prevent cancellation of a probe.
func (s *Service) begin() bool {
	s.workMu.Lock()
	defer s.workMu.Unlock()
	if s.ctx.Err() != nil {
		return false
	}
	s.work.Add(1)
	return true
}

// Start launches one idle sweeper for the lifetime of this service.
func (s *Service) Start() {
	s.startOnce.Do(func() {
		if !s.begin() {
			return
		}
		go func() {
			defer s.work.Done()
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-s.ctx.Done():
					return
				case <-t.C:
					s.sweep()
				}
			}
		}()
	})
}

// OnStop interrupts a stream that shares the desktop lifetime without
// opening a browser session. The caller detaches it on normal disconnect.
func (s *Service) OnStop(closeStream func()) func() bool {
	return context.AfterFunc(s.ctx, closeStream)
}

// Stop drains desktop work before disconnecting. The sandbox owns Chromium,
// its pages and the application listening on the registered port.
func (s *Service) Stop() {
	s.stopOnce.Do(func() {
		s.workMu.Lock()
		s.cancel()
		s.workMu.Unlock()
		s.work.Wait()

		s.mu.Lock()
		defer s.mu.Unlock()
		for id := range s.sessions {
			s.closeLocked(id, "shutdown")
		}
		for name := range s.containers {
			s.dropEngineLocked(name)
		}
		clear(s.desktops)
		clear(s.reg.emptySince)
		clear(s.reg.perContainer)
	})
}

// ShowPreviewOnDesktop follows a successful set_preview without delaying its reply.
func (s *Service) ShowPreviewOnDesktop(sandboxName string, port int, entry string) {
	if sandboxName == "" || port <= 0 || !s.begin() {
		return
	}
	go func() {
		defer s.work.Done()
		ctx, cancel := context.WithTimeout(s.ctx, 90*time.Second)
		defer cancel()
		host, err := s.sbx.SessionHost(ctx, sandboxName)
		if err == nil && host != "" {
			err = s.ShowURL(ctx, sandboxName, host, fmt.Sprintf("http://127.0.0.1:%d%s", port, entry))
		}
		if err != nil {
			log.Debug().Str("sandbox", sandboxName).Int("port", port).Err(err).Msg("show preview on desktop failed")
		}
	}()
}

// ShowURL points a sandbox's desktop page at targetURL without attaching a
// viewer, so the next viewer finds the app already on screen. set_preview
// uses it with the in-sandbox loopback address of the app.
func (s *Service) ShowURL(ctx context.Context, sandboxName, sandboxIP, targetURL string) error {
	if sandboxName == "" || sandboxIP == "" {
		return fmt.Errorf("sandbox name/ip required")
	}
	cdpAddr, novncAddr, err := s.resolvePreviewEndpoints(ctx, sandboxName, sandboxIP)
	if err != nil {
		return err
	}
	if err := s.ensureVNC(ctx, sandboxName, cdpAddr, novncAddr); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if d := s.reuseDesktopLocked(ctx, sandboxName, "about:blank"); d != nil {
		return d.page.Goto(targetURL)
	}
	page, err := s.openTabInSandboxLocked(ctx, sandboxName, cdpAddr, novncAddr, targetURL)
	if err != nil {
		return err
	}
	s.newDesktopLocked(sandboxName, page)
	return nil
}

// OpenInSandbox attaches a viewer to the desktop page of a preview-capable
// sandbox's VNC/CDP stack. The desktop page is the browser's existing page,
// the one the Agent drives, so viewers watch the Agent's screen. It is
// navigated to targetURL only when it shows another origin; about:blank never
// navigates it.
// sandboxIP identifies the publish surface that internal dials must avoid.
func (s *Service) OpenInSandbox(ctx context.Context, sandboxName, sandboxIP, targetURL string) (*Session, error) {
	if sandboxName == "" || sandboxIP == "" {
		return nil, fmt.Errorf("sandbox name/ip required")
	}
	if !s.begin() {
		return nil, s.ctx.Err()
	}
	defer s.work.Done()
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer func() { stop(); cancel() }()
	cdpAddr, novncAddr, err := s.resolvePreviewEndpoints(ctx, sandboxName, sandboxIP)
	if err != nil {
		return nil, err
	}
	if err := s.ensureVNC(ctx, sandboxName, cdpAddr, novncAddr); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.supersedeContainerLocked(sandboxName)

	if s.reg.full() {
		if id, ok := s.reg.lru(); ok {
			s.closeLocked(id, "evicted")
		}
		if s.reg.full() {
			return nil, ErrCapacity
		}
	}

	d := s.reuseDesktopLocked(ctx, sandboxName, targetURL)
	if d == nil {
		page, err := s.openTabInSandboxLocked(ctx, sandboxName, cdpAddr, novncAddr, targetURL)
		if err != nil {
			return nil, err
		}
		d = s.newDesktopLocked(sandboxName, page)
	}
	sess := &Session{
		ID:        uuid.NewString(),
		container: sandboxName,
		page:      d.page,
		view:      &viewerPage{Page: d.page},
		svc:       s,
		done:      make(chan struct{}),
	}
	d.owner = sess
	d.lastSeen = s.reg.now()
	s.sessions[sess.ID] = sess
	s.reg.add(sess.ID, sandboxName)
	log.Info().Str("session", sess.ID).Str("sandbox", sandboxName).Str("url", targetURL).Int("tabs", s.reg.count()).Msg("sandbox preview viewer attached")
	return sess, nil
}

// desktopProbeTimeout bounds the liveness check on a cached desktop page.
const desktopProbeTimeout = 3 * time.Second

// reuseDesktopLocked returns the sandbox's live desktop page, navigated to
// targetURL when it shows another origin. A page that no longer answers is
// dropped together with the CDP engine; nil means open a new one. Caller
// holds s.mu.
func (s *Service) reuseDesktopLocked(ctx context.Context, sandboxName, targetURL string) *desktop {
	d := s.desktops[sandboxName]
	if d == nil {
		return nil
	}
	pctx, cancel := context.WithTimeout(ctx, desktopProbeTimeout)
	cur, err := d.page.URL(pctx)
	cancel()
	if err != nil {
		log.Warn().Str("sandbox", sandboxName).Err(err).Msg("sandbox desktop page gone, reopening")
		s.dropDesktopLocked(sandboxName, d, "desktop-closed")
		s.dropEngineLocked(sandboxName)
		return nil
	}
	if needsNavigate(cur, targetURL) {
		if err := d.page.Goto(targetURL); err != nil {
			log.Warn().Str("sandbox", sandboxName).Str("url", targetURL).Err(err).Msg("sandbox desktop goto failed")
		}
	}
	// Viewers attach to the screen as it is: no raise, refocus or resize.
	// Inspect places the window itself (SetInspect).
	return d
}

// needsNavigate reports whether a reused page at cur must go to target.
// Same origin keeps the page (and whatever path the viewer left it on).
func needsNavigate(cur, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" || target == "about:blank" {
		return false
	}
	cu, err := url.Parse(cur)
	if err != nil {
		return true
	}
	tu, err := url.Parse(target)
	if err != nil {
		return true
	}
	return !strings.EqualFold(cu.Scheme, tu.Scheme) || !strings.EqualFold(cu.Host, tu.Host)
}

// newDesktopLocked registers page as the sandbox's desktop and routes its
// pick events to whichever viewer is attached. Caller holds s.mu.
func (s *Service) newDesktopLocked(sandboxName string, page Page) *desktop {
	d := &desktop{page: page, lastSeen: s.reg.now()}
	page.OnPick(func(p Pick) {
		if v := s.ownerView(sandboxName, d); v == nil || !v.pick(p) {
			_ = page.SetInspect(false)
		}
	})
	page.OnInspectCanceled(func() {
		if v := s.ownerView(sandboxName, d); v != nil {
			v.canceled()
		}
	})
	page.OnDescribeFailed(func() {
		if v := s.ownerView(sandboxName, d); v != nil {
			v.failed()
		}
	})
	s.desktops[sandboxName] = d
	return d
}

func (s *Service) ownerView(sandboxName string, d *desktop) *viewerPage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.desktops[sandboxName] != d || d.owner == nil {
		return nil
	}
	return d.owner.view
}

// dropDesktopLocked closes the desktop page and detaches its viewer. Caller
// holds s.mu.
func (s *Service) dropDesktopLocked(sandboxName string, d *desktop, reason string) {
	if s.desktops[sandboxName] != d {
		return
	}
	if d.owner != nil {
		s.closeLocked(d.owner.ID, reason)
	}
	delete(s.desktops, sandboxName)
	_ = d.page.Close()
}

// dropEngineLocked disconnects the cached CDP engine for a sandbox. Caller
// holds s.mu.
func (s *Service) dropEngineLocked(sandboxName string) {
	if cs, ok := s.containers[sandboxName]; ok {
		_ = cs.engine.Close()
		delete(s.containers, sandboxName)
	}
}

// supersedeContainerLocked closes existing sessions in sandboxName when the
// per-container cap is reached (later connection wins). Caller holds s.mu.
func (s *Service) supersedeContainerLocked(sandboxName string) {
	if s.reg.containerCount(sandboxName) < s.reg.maxPerContainer {
		return
	}
	for id, sess := range s.sessions {
		if sess.container != sandboxName {
			continue
		}
		log.Info().
			Str("reason", "superseded").
			Str("old_session", id).
			Str("sandbox", sandboxName).
			Str("container", sandboxName).
			Msg("sandbox preview session superseded")
		s.closeLocked(id, "superseded")
	}
}

// openTabInSandboxLocked dials CDP and opens the sandbox's desktop page.
// On NewTab failure the cached engine is evicted and redialed once. Caller
// holds s.mu.
func (s *Service) openTabInSandboxLocked(ctx context.Context, sandboxName, cdpAddr, novncAddr, targetURL string) (Page, error) {
	cs, err := s.attachSandboxLocked(ctx, sandboxName, cdpAddr, novncAddr)
	if err != nil {
		return nil, err
	}
	page, err := cs.engine.OpenDesktop(ctx, targetURL)
	if err != nil {
		log.Warn().Str("sandbox", sandboxName).Err(err).Msg("cdp engine evicted, redialing")
		s.dropEngineLocked(sandboxName)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cs, err = s.attachSandboxLocked(ctx, sandboxName, cdpAddr, novncAddr)
		if err != nil {
			return nil, err
		}
		page, err = cs.engine.OpenDesktop(ctx, targetURL)
		if err != nil {
			s.dropEngineLocked(sandboxName)
			return nil, fmt.Errorf("open tab: %w", err)
		}
	}
	log.Info().Str("sandbox", sandboxName).Str("url", targetURL).Msg("sandbox desktop page opened")
	return page, nil
}

// EnsureSandboxVNC starts /usr/local/bin/vnc-preview.sh inside the sandbox (over
// SSH) when CDP/websockify are not yet reachable (idempotent).
func (s *Service) EnsureSandboxVNC(ctx context.Context, sandboxName, sandboxIP string) error {
	cdpAddr, novncAddr, err := s.resolvePreviewEndpoints(ctx, sandboxName, sandboxIP)
	if err != nil {
		return err
	}
	return s.ensureVNC(ctx, sandboxName, cdpAddr, novncAddr)
}

func (s *Service) ensureVNC(ctx context.Context, sandboxName, cdpAddr, novncAddr string) error {
	checkReady := func() bool {
		return s.readyProbe(ctx, cdpAddr, novncAddr)
	}
	if checkReady() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.sbx.Exec(ctx, sandboxName, 90*time.Second, "/usr/local/bin/vnc-preview.sh"); err != nil {
		log.Warn().Str("sandbox", sandboxName).Err(err).Msg("vnc-preview.sh exec failed; probing anyway")
	}
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if checkReady() {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	log.Warn().Str("sandbox", sandboxName).Msg("vnc-preview health check failed")
	return fmt.Errorf("browser not started: sandbox %s VNC/CDP not ready (preview stack did not start; check /tmp/sandbox-vnc-*.log)", sandboxName)
}

func (s *Service) probeVNCReady(ctx context.Context, cdpAddr, novncAddr string) bool {
	cdpAddr = preferIPAddr(ctx, cdpAddr)
	novncAddr = preferIPAddr(ctx, novncAddr)
	cdpHost, cdpP := splitHostPort(cdpAddr)
	if cdpHost == "" {
		return false
	}
	novncHost, novncP := splitHostPort(novncAddr)
	if novncHost == "" {
		return false
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(novncHost, strconv.Itoa(novncP)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	tabCtx, tabCancel := context.WithTimeout(ctx, 5*time.Second)
	defer tabCancel()
	if !s.probeTabCreate(tabCtx, cdpHost, cdpP) {
		log.Warn().Str("cdp", cdpAddr).Msg("vnc-preview tab probe failed")
		return false
	}
	return true
}

// setCDPRequestHost forces Host to 127.0.0.1:<port> so Chromium accepts
// DevTools HTTP when the dial target is still a DNS name. Prefer preferIPAddr
// for WebSocket; rod keeps the dial host in the WS URL Host header.
func setCDPRequestHost(req *http.Request, port int) {
	if req == nil || port <= 0 {
		return
	}
	req.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

// probeTabCreate asks Chromium to allocate a hidden target. A hidden target has
// no tab or window and Chromium disposes it when this CDP connection closes.
func (s *Service) probeTabCreate(ctx context.Context, host string, port int) bool {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/json/version", nil)
	if err != nil {
		return false
	}
	setCDPRequestHost(req, port)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	var version struct {
		WebSocketURL string `json:"webSocketDebuggerUrl"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&version) != nil {
		return false
	}
	endpoint, err := url.Parse(version.WebSocketURL)
	if err != nil || !strings.HasPrefix(endpoint.Path, "/devtools/browser/") {
		return false
	}
	// Discovery reports the loopback Host header. Dial the published sandbox
	// address while retaining that Host for Chromium's WebSocket handshake.
	wsURL := url.URL{Scheme: "ws", Host: addr, Path: endpoint.Path}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL.String(), http.Header{"Host": {req.Host}})
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err := conn.WriteJSON(map[string]any{"id": 1, "method": "Target.createTarget",
		"params": map[string]any{"url": "about:blank", "background": true, "hidden": true}}); err != nil {
		return false
	}
	var reply struct {
		ID     int
		Result struct{ TargetID string }
	}
	return conn.ReadJSON(&reply) == nil && reply.ID == 1 && reply.Result.TargetID != ""
}

// attachSandboxLocked dials CDP on an existing sandbox (or reuses a cached engine).
func (s *Service) attachSandboxLocked(ctx context.Context, name, cdpAddr, novncAddr string) (*containerState, error) {
	if cs, ok := s.containers[name]; ok && cs.engine != nil {
		return cs, nil
	}
	dialCDP := preferIPAddr(ctx, cdpAddr)
	host, _ := splitHostPort(dialCDP)
	if net.ParseIP(host) == nil {
		return nil, fmt.Errorf("connect sandbox cdp: dial host %q is not an IP (Chrome DevTools rejects DNS Host on websocket)", host)
	}
	eng, err := s.dial(ctx, "http://"+dialCDP)
	if err != nil {
		return nil, fmt.Errorf("connect sandbox cdp: %w", err)
	}
	cs := &containerState{novncAddr: preferIPAddr(ctx, novncAddr), engine: eng}
	s.containers[name] = cs
	return cs, nil
}

// Stats returns current tab-pool occupancy. Safe for concurrent use.
func (s *Service) Stats() StatsSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return StatsSnapshot{
		TabCount:       s.reg.count(),
		MaxTabs:        s.reg.maxTabs,
		ContainerCount: len(s.containers),
	}
}

// SetMaxTabs updates the global tab cap at runtime. Shrinking does not evict
// existing sessions; LRU applies only when new sessions open while at capacity.
func (s *Service) SetMaxTabs(n int) error {
	if n < 1 {
		return ErrInvalidMaxTabs
	}
	s.mu.Lock()
	s.reg.maxTabs = n
	s.mu.Unlock()
	return nil
}

// CloseSession tears down one session.
func (s *Service) CloseSession(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked(id, "closed")
}

func (s *Service) touch(id string) {
	s.mu.Lock()
	s.reg.touch(id)
	s.mu.Unlock()
}

// closeLocked detaches a viewer and clears accounting. The desktop page stays
// open; only inspect mode is left. Caller holds s.mu.
func (s *Service) closeLocked(id, reason string) {
	sess, ok := s.sessions[id]
	if !ok {
		return
	}
	sess.reason = reason
	if d := s.desktops[sess.container]; d != nil && d.owner == sess {
		d.owner = nil
		d.lastSeen = s.reg.now()
		_ = d.page.SetInspect(false)
	}
	delete(s.sessions, id)
	s.reg.remove(id)
	close(sess.done)
}

// sweep detaches idle viewers, closes desktop pages past DesktopIdleTTL,
// forgets desktops whose page no longer answers (sandbox recycled), and
// disconnects CDP engines of sandboxes without a viewer or desktop beyond
// ContainerIdleTTL. It never destroys containers — the sandbox-gateway owns
// their lifecycle.
func (s *Service) sweep() {
	s.mu.Lock()
	for _, id := range s.reg.idle(s.cfg.TabIdleTTL) {
		s.closeLocked(id, "idle")
	}
	if ttl := s.cfg.DesktopIdleTTL; ttl > 0 {
		cutoff := s.reg.now().Add(-ttl)
		for name, d := range s.desktops {
			if d.owner == nil && d.lastSeen.Before(cutoff) {
				s.dropDesktopLocked(name, d, "desktop-closed")
			}
		}
	}
	unattended := map[string]*desktop{}
	for name, d := range s.desktops {
		if d.owner == nil {
			unattended[name] = d
		}
	}
	s.mu.Unlock()

	// Probe outside the lock: a recycled sandbox makes the call wait for the timeout.
	var gone []string
	for name, d := range unattended {
		ctx, cancel := context.WithTimeout(s.ctx, desktopProbeTimeout)
		_, err := d.page.URL(ctx)
		cancel()
		if err != nil {
			gone = append(gone, name)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range gone {
		if d := s.desktops[name]; d == unattended[name] && d.owner == nil {
			delete(s.desktops, name)
			s.dropEngineLocked(name)
			s.reg.forgetContainer(name)
		}
	}
	for _, name := range s.reg.reapableContainers(s.cfg.ContainerIdleTTL) {
		if _, ok := s.desktops[name]; ok {
			continue
		}
		s.dropEngineLocked(name)
		s.reg.forgetContainer(name)
	}
}
