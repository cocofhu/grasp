package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	preview "github.com/cocofhu/grasp/plugins/agent-loop/preview"
	previewsettings "github.com/cocofhu/grasp/plugins/agent-loop/preview/settings"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	sandboxsettings "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

type memPreviewStore struct {
	ports []PreviewPort
	err   error
}

func (m *memPreviewStore) ReplacePreview(_ context.Context, rec PreviewPort) error {
	if m.err != nil {
		return m.err
	}
	kept := m.ports[:0]
	for _, p := range m.ports {
		if p.SessionID == rec.SessionID {
			continue
		}
		kept = append(kept, p)
	}
	m.ports = append(kept, rec)
	return nil
}
func (m *memPreviewStore) ActivePreview(sessionID string) (*PreviewPort, error) {
	if m.err != nil {
		return nil, m.err
	}
	for i, p := range m.ports {
		if p.SessionID == sessionID {
			return &m.ports[i], nil
		}
	}
	return nil, nil
}

type fakePreviewOps struct {
	policy  *preview.Policy
	name    string
	ok      bool
	healthy bool
	up      string
	shown   []string
	direct  bool
	// probeSeq, when set, answers successive probes before falling back to healthy.
	probeSeq     []bool
	probes       int
	detachErr    error
	detachChecks int
	// detachProbes records the probe count when the detach check ran.
	detachProbes int
}

func (f *fakePreviewOps) SandboxForSession(string) (string, bool) { return f.name, f.ok }
func (f *fakePreviewOps) ProbeHTTPPort(context.Context, string, int) bool {
	f.probes++
	if f.probes <= len(f.probeSeq) {
		return f.probeSeq[f.probes-1]
	}
	return f.healthy
}
func (f *fakePreviewOps) DetachedListener(context.Context, string, int) (int, error) {
	f.detachChecks++
	f.detachProbes = f.probes
	if f.detachErr != nil {
		return 0, f.detachErr
	}
	return 4242, nil
}

// listenPreviewOps adds in-sandbox listen addresses to fakePreviewOps.
type listenPreviewOps struct {
	*fakePreviewOps
	addrs []string
	err   error
}

func (l *listenPreviewOps) ListenAddrs(context.Context, string, int) ([]string, error) {
	return l.addrs, l.err
}

func fastPreviewProbe(t *testing.T) {
	t.Helper()
	prev := previewProbeInterval
	previewProbeInterval = time.Millisecond
	t.Cleanup(func() { previewProbeInterval = prev })
}

func TestSetPreviewProbesBeforeDetachCheck(t *testing.T) {
	fastPreviewProbe(t)
	h := newToolHost(&memStore{})
	ops := &fakePreviewOps{name: "sb", ok: true, healthy: true, probeSeq: []bool{false, false}, up: "http://10.0.0.1:1"}
	h.SetPreviewSandboxOps(ops)
	if _, err := h.setPreviewPort(t.Context(), "r", 3000, "", ""); err != nil {
		t.Fatalf("app that binds on the third probe should register: %v", err)
	}
	if ops.detachChecks != 1 || ops.detachProbes != 3 {
		t.Fatalf("detach check must run after a successful probe: checks=%d probesBefore=%d", ops.detachChecks, ops.detachProbes)
	}
	if ops.probes != 3 {
		t.Fatalf("the check leaves the listener alone, so no re-probe: probes=%d", ops.probes)
	}
}

func TestSetPreviewUnreachableSkipsDetachCheck(t *testing.T) {
	fastPreviewProbe(t)
	h := newToolHost(&memStore{})
	ops := &fakePreviewOps{name: "sb", ok: true, healthy: false}
	h.SetPreviewSandboxOps(ops)
	_, err := h.setPreviewPort(t.Context(), "r", 3000, "", "")
	if err == nil {
		t.Fatal("unreachable port should fail")
	}
	if ops.detachChecks != 0 {
		t.Fatalf("detach check must not run on an unreachable port, got %d", ops.detachChecks)
	}
	if ops.probes != previewProbeAttempts {
		t.Fatalf("probes=%d want %d", ops.probes, previewProbeAttempts)
	}
	if !strings.Contains(err.Error(), "127.0.0.1:3000") {
		t.Fatalf("error should say how to bind: %v", err)
	}
}

func TestSetPreviewUnreachableNamesListenAddress(t *testing.T) {
	fastPreviewProbe(t)
	cases := []struct {
		name  string
		addrs []string
		err   error
		up    string
		want  []string
	}{
		{"loopback", []string{"127.0.0.1:3000", "[::1]:3000"}, nil, "http://127.0.0.1:45000", []string{"已在 127.0.0.1:3000, [::1]:3000 监听", "没有响应"}},
		{"none", nil, nil, "", []string{"没有进程在监听"}},
		{"wildcard", []string{"0.0.0.0:3000"}, nil, "http://example.test:3000", []string{"已在 0.0.0.0:3000 监听", "没有响应"}},
		{"runtime disconnected", []string{"0.0.0.0:3000"}, nil, "", []string{"Runtime 连接不可用"}},
		{"inspect error", nil, errors.New("ssh down"), "", []string{"不可达", "127.0.0.1:3000"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newToolHost(&memStore{})
			h.SetPreviewSandboxOps(&listenPreviewOps{fakePreviewOps: &fakePreviewOps{name: "sb", ok: true, up: tc.up}, addrs: tc.addrs, err: tc.err})
			_, err := h.setPreviewPort(t.Context(), "r", 3000, "", "")
			if err == nil {
				t.Fatal("want error")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Fatalf("error %q missing %q", err, w)
				}
			}
		})
	}
}

func TestSetPreviewDetachCheckErrorCarriesReason(t *testing.T) {
	fastPreviewProbe(t)
	h := newToolHost(&memStore{})
	ops := &fakePreviewOps{name: "sb", ok: true, healthy: true, detachErr: errors.New("preview: cannot see the process listening on port 3000 (exit status 1)")}
	h.SetPreviewSandboxOps(ops)
	_, err := h.setPreviewPort(t.Context(), "r", 3000, "", "")
	if err == nil || !strings.Contains(err.Error(), "cannot see the process") || !strings.Contains(err.Error(), "可以访问") {
		t.Fatalf("check failure should keep the script reason: %v", err)
	}
}

func TestSetPreviewRefusesListenerAttachedToAgent(t *testing.T) {
	fastPreviewProbe(t)
	store := &memPreviewStore{}
	h := newToolHost(&memStore{})
	h.SetPreviewStore(store)
	attached := &AttachedListenerError{Port: 3000, PID: 41, Cwd: "/root/workspace", Cmd: "npm run dev"}
	h.SetPreviewSandboxOps(&fakePreviewOps{name: "sb", ok: true, healthy: true, detachErr: attached})
	_, err := h.setPreviewPort(t.Context(), "r", 3000, "", "")
	if err == nil || err.Error() != attached.Error() {
		t.Fatalf("the Agent must get the relaunch hint verbatim: %v", err)
	}
	for _, want := range []string{"本轮结束时会被一起关掉", "kill 41;", "(cd /root/workspace && setsid nohup npm run dev </dev/null >/tmp/preview-3000.log 2>&1 &)"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("hint missing %q: %s", want, err)
		}
	}
	if len(store.ports) != 0 {
		t.Fatalf("an attached listener must not be registered: %+v", store.ports)
	}
	if _, ok := h.ActivePreview("r"); ok {
		t.Fatal("no active preview expected")
	}
}

func (f *fakePreviewOps) PreviewUpstream(context.Context, string, int) (string, bool) {
	if f.up == "" {
		return "", false
	}
	return f.up, true
}
func (f *fakePreviewOps) ShowPreviewOnDesktop(sandboxName string, port int, entry string) {
	f.shown = append(f.shown, fmt.Sprintf("%s:%d%s", sandboxName, port, entry))
}
func (f *fakePreviewOps) DirectPreview(string) bool { return f.direct }
func (f *fakePreviewOps) PreviewAddresses(string) previewtypes.Addresses {
	return f.policy.Addresses("", true)
}

// useDirectExposure gives h the policy of a single direct gateway connection.
func useDirectExposure(t *testing.T, ops *fakePreviewOps) {
	t.Helper()
	pol, _, err := preview.NewPolicy(previewsettings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com", Connections: []sandboxsettings.PreviewConnection{{BaseURL: "https://apps.other.test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ops.policy = pol
}

func TestParsePreviewPortTypes(t *testing.T) {
	cases := []struct {
		in   any
		want int
		ok   bool
	}{
		{float64(3000), 3000, true},
		{int(80), 80, true},
		{int64(443), 443, true},
		{"8080", 8080, true},
		{" 9 ", 9, true},
		{"bad", 0, false},
		{true, 0, false},
	}
	for _, tc := range cases {
		got, err := parsePreviewPort(tc.in)
		if tc.ok {
			if err != nil || got != tc.want {
				t.Fatalf("in=%v got=%d err=%v", tc.in, got, err)
			}
		} else if err == nil {
			t.Fatalf("in=%v want error", tc.in)
		}
	}
}

func TestActivePreviewUsesSharedStoreWhenConfigured(t *testing.T) {
	h := newToolHost(&memStore{})
	store := &memPreviewStore{ports: []PreviewPort{{
		SessionID: "r", Port: 1, Label: "db", ProxyURL: "/preview/r/1/",
	}}}
	ops := &fakePreviewOps{name: "sb", ok: true, healthy: true, up: "http://10.0.0.1:1"}
	h.SetPreviewSandboxOps(ops)
	unbind, err := h.BindPreviewDesktop(ops)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unbind)

	// Without a shared store, registrations belong to this host.
	h.mu.Lock()
	h.previewMem = map[string]PreviewPort{"r": {
		SessionID: "r", Port: 2, Label: "mem", ProxyURL: "/preview/r/2/",
	}}
	h.mu.Unlock()
	if active, ok := h.ActivePreview("r"); !ok || active.Port != 2 {
		t.Fatalf("active=%+v ok=%v", active, ok)
	}

	h.SetPreviewStore(store)
	if active, ok := h.ActivePreview("r"); !ok || active.Port != 1 {
		t.Fatalf("persisted registration not visible: %+v", active)
	}

	reg, err := h.setPreviewPort(t.Context(), "r", 3000, "web", "")
	if err != nil || reg.ProxyURL == "" {
		t.Fatalf("setPreviewPort: %v %+v", err, reg)
	}
	if err := store.ReplacePreview(t.Context(), PreviewPort{SessionID: "r", Port: 3001}); err != nil {
		t.Fatal(err)
	}
	if active, ok := h.ActivePreview("r"); !ok || active.Port != 3001 {
		t.Fatalf("another controller replaced the preview: %+v", active)
	}
	if len(ops.shown) != 1 || ops.shown[0] != "sb:3000/" {
		t.Fatalf("shown=%v", ops.shown)
	}
	if _, err := h.setPreviewPort(t.Context(), "r", 0, "", ""); err == nil {
		t.Fatal("port 0")
	}
	if _, err := h.setPreviewPort(t.Context(), "r", 70000, "", ""); err == nil {
		t.Fatal("port high")
	}
	_ = time.Second
}

func TestSetPreviewDirectStillShowsDesktopAndSetsDirectURL(t *testing.T) {
	h := newToolHost(&memStore{})
	ops := &fakePreviewOps{name: "sb", ok: true, healthy: true, up: "http://10.0.0.8:18081", direct: true}
	h.SetPreviewSandboxOps(ops)
	unbind, err := h.BindPreviewDesktop(ops)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unbind)
	useDirectExposure(t, ops)
	if _, err := h.setPreviewPort(t.Context(), "r", 18081, "web", "/demo?x=1"); err != nil {
		t.Fatal(err)
	}
	if len(ops.shown) != 1 || ops.shown[0] != "sb:18081/demo?x=1" {
		t.Fatalf("direct mode must still show the app on the desktop: %v", ops.shown)
	}
	active, ok := h.ActivePreview("r")
	if !ok || active.Mode != "direct" || active.ExposeKey == "" || active.DirectURL != "https://"+active.ExposeKey+".apps.other.test/demo?x=1" {
		t.Fatalf("active=%+v ok=%v", active, ok)
	}
}
