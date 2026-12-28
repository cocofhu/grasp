package browser

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

var (
	// ErrCapacity is returned when the global tab cap is reached and no tab can
	// be evicted to make room.
	ErrCapacity = errors.New("preview capacity reached")
	// ErrInvalidMaxTabs is returned when SetMaxTabs is called with n < 1.
	ErrInvalidMaxTabs = errors.New("max tabs must be at least 1")
	// ErrInternalEndpointMissing indicates a missing or unusable desktop launch.
	ErrInternalEndpointMissing = errors.New("sandbox desktop launch missing")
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
	launch desktopLaunch
	engine Engine
}

// desktop is the one long-lived page a sandbox's VNC display shows. Viewers
// attach to it; it outlives them so reconnecting keeps the page state.
type desktop struct {
	page        Page
	owner       *Session
	viewerOrder uint64
	lastSeen    time.Time
}

// Service manages the desktop page inside each preview-capable sandbox and the
// viewer sessions attached to it. It dials each sandbox's in-container
// CDP/websockify; it never creates or destroys containers (the sandbox-gateway
// owns that). Safe for concurrent use.
type Service struct {
	sbx  Sandbox
	cfg  Config
	dial engineDialer

	readyProbe func(context.Context, desktopLaunch) bool
	nextViewer atomic.Uint64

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
	ID         string
	container  string
	page       Page
	view       *viewerPage
	svc        *Service
	life       context.Context
	cancel     context.CancelFunc
	launch     desktopLaunch
	viewer     Viewer
	authorized func(context.Context, Viewer) bool
	screen     bool
	reason     string
}

// Page is this viewer's handle on the desktop page. Pick callbacks set on it
// fire only while the viewer is attached, and closing it is a no-op.
func (se *Session) Page() Page { return se.view }

// Context cancels pending work as soon as the viewer detaches.
func (se *Session) Context() context.Context { return se.life }

// Done is closed when the viewer is detached (by the client, idle sweep,
// supersede, or LRU eviction). Reason explains why.
func (se *Session) Done() <-chan struct{} { return se.life.Done() }

// Reason returns the terminal reason after Done has closed.
func (se *Session) Reason() string { return se.reason }

// Touch marks the session active (defers idle reclamation).
func (se *Session) Touch() { se.svc.touch(se.ID) }

// Close detaches the viewer. The desktop page stays open.
func (se *Session) Close() { se.svc.CloseSession(se.ID) }

// viewerPage routes the shared page's pick callbacks to one viewer.
type viewerPage struct {
	session    *Session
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

// The pool-qualified sandbox and its observed launch select all three
// services. No published address or browser-supplied authority can route them.
type desktopLaunch struct {
	name, binding string
}

func (s *Service) resolveDesktop(ctx context.Context, name string) (desktopLaunch, error) {
	if err := s.ctx.Err(); err != nil {
		return desktopLaunch{}, err
	}
	if s.sbx == nil || name == "" {
		return desktopLaunch{}, ErrInternalEndpointMissing
	}
	binding, err := s.sbx.Desktop(ctx, name)
	if err != nil {
		return desktopLaunch{}, fmt.Errorf("%w: %w", ErrInternalEndpointMissing, err)
	}
	if binding == "" {
		return desktopLaunch{}, ErrInternalEndpointMissing
	}
	return desktopLaunch{name: name, binding: binding}, nil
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
	launch, err := s.resolveDesktop(ctx, sandboxName)
	if err != nil {
		return err
	}
	if err := s.ensureVNC(ctx, launch); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if err := s.selectLaunchLocked(ctx, launch); err != nil {
		return err
	}
	if d := s.reuseDesktopLocked(ctx, sandboxName, "about:blank"); d != nil {
		return d.page.Goto(targetURL)
	}
	page, err := s.openTabInSandboxLocked(ctx, launch, targetURL)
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
// The HTTP owner check follows this viewer for the lifetime of the handle.
func (s *Service) OpenInSandbox(ctx context.Context, viewer Viewer, authorized func(context.Context, Viewer) bool, targetURL string) (*Session, error) {
	sandboxName := viewer.Name
	if sandboxName == "" || viewer.User == "" || viewer.SandboxID == 0 || authorized == nil {
		return nil, ErrViewerClosed
	}
	if !s.begin() {
		return nil, s.ctx.Err()
	}
	defer s.work.Done()
	// Record arrival before any lookup or probe can reorder concurrent opens.
	order := s.nextViewer.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer func() { stop(); cancel() }()
	if !authorized(ctx, viewer) {
		return nil, ErrViewerClosed
	}
	launch, err := s.resolveDesktop(ctx, sandboxName)
	if err != nil {
		return nil, err
	}
	if err := s.ensureVNC(ctx, launch); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !authorized(ctx, viewer) {
		return nil, ErrViewerClosed
	}
	// Only a viewer that actually attached to this desktop can retire an
	// earlier request. Keep its order even if that viewer has since closed.
	if d := s.desktops[sandboxName]; d != nil && d.viewerOrder > order {
		return nil, ErrViewerClosed
	}
	if err := s.selectLaunchLocked(ctx, launch); err != nil {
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
		page, err := s.openTabInSandboxLocked(ctx, launch, targetURL)
		if err != nil {
			return nil, err
		}
		d = s.newDesktopLocked(sandboxName, page)
	}
	life, closeViewer := context.WithCancel(context.Background())
	sess := &Session{
		ID:        uuid.NewString(),
		container: sandboxName,
		page:      d.page,
		viewer:    viewer, authorized: authorized,
		svc:  s,
		life: life, cancel: closeViewer, launch: launch,
	}
	sess.view = &viewerPage{session: sess}
	d.owner = sess
	d.viewerOrder = order
	d.lastSeen = s.reg.now()
	s.sessions[sess.ID] = sess
	s.reg.add(sess.ID, sandboxName)
	log.Info().Str("session", sess.ID).Str("sandbox", sandboxName).Str("url", targetURL).Int("tabs", s.reg.count()).Msg("sandbox preview viewer attached")
	return sess, nil
}

// A delayed readiness probe must not evict a newer viewer. Recheck
// before replacing cached state, including pages without an attached viewer.
func (s *Service) selectLaunchLocked(ctx context.Context, launch desktopLaunch) error {
	current, err := s.resolveDesktop(ctx, launch.name)
	if err != nil || current != launch {
		return ErrInternalEndpointMissing
	}
	if cs := s.containers[launch.name]; cs == nil || cs.launch == launch {
		return nil
	}
	for id, se := range s.sessions {
		if se.container == launch.name {
			s.closeLocked(id, "gateway")
		}
	}
	if d := s.desktops[launch.name]; d != nil {
		s.dropDesktopLocked(launch.name, d, "desktop-closed")
	}
	s.dropEngineLocked(launch.name)
	return nil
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
func (s *Service) openTabInSandboxLocked(ctx context.Context, launch desktopLaunch, targetURL string) (Page, error) {
	sandboxName := launch.name
	cs, err := s.attachSandboxLocked(ctx, launch)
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
		cs, err = s.attachSandboxLocked(ctx, launch)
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
func (s *Service) EnsureSandboxVNC(ctx context.Context, sandboxName string) error {
	launch, err := s.resolveDesktop(ctx, sandboxName)
	if err != nil {
		return err
	}
	return s.ensureVNC(ctx, launch)
}

func (s *Service) ensureVNC(ctx context.Context, launch desktopLaunch) error {
	sandboxName := launch.name
	checkReady := func() bool {
		return s.readyProbe(ctx, launch)
	}
	if checkReady() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.sbx.StartDesktop(ctx, sandboxName, launch.binding); err != nil {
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
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	log.Warn().Str("sandbox", sandboxName).Msg("vnc-preview health check failed")
	return fmt.Errorf("browser not started: sandbox %s VNC/CDP not ready (preview stack did not start; check /tmp/sandbox-vnc-*.log)", sandboxName)
}

func (s *Service) probeVNCReady(ctx context.Context, launch desktopLaunch) bool {
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, err := s.sbx.OpenDesktop(probe, launch.name, launch.binding)
	if err != nil {
		return false
	}
	_ = conn.Close()
	tabCtx, tabCancel := context.WithTimeout(ctx, 5*time.Second)
	defer tabCancel()
	if !s.browserDial(launch).probeTabCreate(tabCtx) {
		log.Warn().Str("sandbox", launch.name).Msg("vnc-preview tab probe failed")
		return false
	}
	return true
}

// attachSandboxLocked dials CDP on an existing sandbox (or reuses a cached engine).
func (s *Service) attachSandboxLocked(ctx context.Context, launch desktopLaunch) (*containerState, error) {
	name := launch.name
	if cs := s.containers[name]; cs != nil && cs.launch == launch && cs.engine != nil {
		return cs, nil
	}
	eng, err := s.dial(ctx, s.browserDial(launch))
	if err != nil {
		return nil, fmt.Errorf("connect sandbox cdp: %w", err)
	}
	cs := &containerState{launch: launch, engine: eng}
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
	s.endSession(id, "closed")
}

func (s *Service) endSession(id, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked(id, reason)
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
	sess.cancel()
	if d := s.desktops[sess.container]; d != nil && d.owner == sess {
		d.owner = nil
		d.lastSeen = s.reg.now()
		_ = d.page.SetInspect(false)
	}
	delete(s.sessions, id)
	s.reg.remove(id)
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
