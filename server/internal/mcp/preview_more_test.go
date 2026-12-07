package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/previewexpose/legacy"
)

type memPreviewStore struct {
	ports []PreviewPort
	err   error
}

func (m *memPreviewStore) ReplacePreview(rec PreviewPort) error {
	if m.err != nil {
		return m.err
	}
	kept := m.ports[:0]
	for _, p := range m.ports {
		if p.RunID == rec.RunID && p.NodeID == rec.NodeID {
			continue
		}
		if rec.SandboxName != "" && p.SandboxName == rec.SandboxName {
			continue
		}
		kept = append(kept, p)
	}
	m.ports = append(kept, rec)
	return nil
}
func (m *memPreviewStore) ActivePreview(runID, nodeID string) (*PreviewPort, error) {
	if m.err != nil {
		return nil, m.err
	}
	for i, p := range m.ports {
		if p.RunID == runID && p.NodeID == nodeID {
			return &m.ports[i], nil
		}
	}
	return nil, nil
}
func (m *memPreviewStore) ActivePreviewForSandbox(sandboxName string) (*PreviewPort, error) {
	for i, p := range m.ports {
		if p.SandboxName == sandboxName {
			return &m.ports[i], nil
		}
	}
	return nil, nil
}

type fakePreviewOps struct {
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

func (f *fakePreviewOps) SandboxForRunNode(string, string) (string, bool) { return f.name, f.ok }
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
	h := NewHost(&memStore{})
	ops := &fakePreviewOps{name: "sb", ok: true, healthy: true, probeSeq: []bool{false, false}, up: "http://10.0.0.1:1"}
	h.SetPreviewSandboxOps(ops)
	if _, err := h.setPreviewPort("r", "n", 3000, ""); err != nil {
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
	h := NewHost(&memStore{})
	ops := &fakePreviewOps{name: "sb", ok: true, healthy: false}
	h.SetPreviewSandboxOps(ops)
	_, err := h.setPreviewPort("r", "n", 3000, "")
	if err == nil {
		t.Fatal("unreachable port should fail")
	}
	if ops.detachChecks != 0 {
		t.Fatalf("detach check must not run on an unreachable port, got %d", ops.detachChecks)
	}
	if ops.probes != previewProbeAttempts {
		t.Fatalf("probes=%d want %d", ops.probes, previewProbeAttempts)
	}
	if !strings.Contains(err.Error(), "0.0.0.0:3000") {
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
		{"loopback", []string{"127.0.0.1:3000", "[::1]:3000"}, nil, "", []string{"只监听在 127.0.0.1:3000, [::1]:3000", "0.0.0.0:3000"}},
		{"none", nil, nil, "", []string{"没有进程在监听"}},
		{"wildcard", []string{"0.0.0.0:3000"}, nil, "http://example.test:3000", []string{"已在 0.0.0.0:3000 监听", "没有响应"}},
		{"unpublished", []string{"0.0.0.0:3000"}, nil, "", []string{"网关没有可用的端口映射"}},
		{"inspect error", nil, errors.New("ssh down"), "", []string{"不可达", "0.0.0.0:3000"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHost(&memStore{})
			h.SetPreviewSandboxOps(&listenPreviewOps{fakePreviewOps: &fakePreviewOps{name: "sb", ok: true, up: tc.up}, addrs: tc.addrs, err: tc.err})
			_, err := h.setPreviewPort("r", "n", 3000, "")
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
	h := NewHost(&memStore{})
	ops := &fakePreviewOps{name: "sb", ok: true, healthy: true, detachErr: errors.New("preview: cannot see the process listening on port 3000 (exit status 1)")}
	h.SetPreviewSandboxOps(ops)
	_, err := h.setPreviewPort("r", "n", 3000, "")
	if err == nil || !strings.Contains(err.Error(), "cannot see the process") || !strings.Contains(err.Error(), "可以访问") {
		t.Fatalf("check failure should keep the script reason: %v", err)
	}
}

func TestSetPreviewRefusesListenerAttachedToAgent(t *testing.T) {
	fastPreviewProbe(t)
	store := &memPreviewStore{}
	h := NewHost(&memStore{})
	h.SetPreviewStore(store)
	attached := &AttachedListenerError{Port: 3000, PID: 41, Cwd: "/root/workspace", Cmd: "npm run dev"}
	h.SetPreviewSandboxOps(&fakePreviewOps{name: "sb", ok: true, healthy: true, detachErr: attached})
	_, err := h.setPreviewPort("r", "n", 3000, "")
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
	if _, ok := h.ActivePreview("r", "n"); ok {
		t.Fatal("no active preview expected")
	}
}

func TestAllLoopback(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:3000":   true,
		"[::1]:3000":       true,
		"localhost:3000":   true,
		"0.0.0.0:3000":     false,
		"*:3000":           false,
		"[::]:3000":        false,
		"10.0.0.5:3000":    false,
		"[fe80::1%eth0]:3": false,
	}
	for in, want := range cases {
		if got := allLoopback([]string{in}); got != want {
			t.Fatalf("allLoopback(%q)=%v want %v", in, got, want)
		}
	}
	if allLoopback([]string{"127.0.0.1:1", "0.0.0.0:1"}) {
		t.Fatal("mixed list is not loopback-only")
	}
}
func (f *fakePreviewOps) PreviewUpstream(context.Context, string, int) (string, bool) {
	if f.up == "" {
		return "", false
	}
	return f.up, true
}
func (f *fakePreviewOps) ShowPreviewOnDesktop(sandboxName string, port int) {
	f.shown = append(f.shown, fmt.Sprintf("%s:%d", sandboxName, port))
}
func (f *fakePreviewOps) DirectPreview(string, string) bool       { return f.direct }
func (f *fakePreviewOps) PreviewConnection(string) (string, bool) { return "", true }

// useDirectExposure gives h the policy of a single direct gateway connection.
func useDirectExposure(t *testing.T, h *Host) {
	t.Helper()
	pol, _, err := previewexpose.NewPolicy(previewexpose.PolicyOptions{
		Connections: []previewexpose.ConnSpec{{Transport: "direct"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.SetPreviewExposePolicy(pol)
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

func TestActivePreviewPrefersMemory(t *testing.T) {
	h := NewHost(&memStore{})
	store := &memPreviewStore{ports: []PreviewPort{{
		RunID: "r", NodeID: "n", Port: 1, Label: "db", ProxyURL: "/preview/r/n/1/",
	}}}
	h.SetPreviewStore(store)
	h.SetPreviewSandboxOps(&fakePreviewOps{name: "sb", ok: true, healthy: true, up: "http://10.0.0.1:1"})

	// A newly registered memory value supersedes the persisted value.
	h.mu.Lock()
	h.previewMem = map[string]PreviewPort{"r|n": {
		RunID: "r", NodeID: "n", Port: 2, Label: "mem", ProxyURL: "/preview/r/n/2/",
	}}
	h.mu.Unlock()
	if active, ok := h.ActivePreview("r", "n"); !ok || active.Port != 2 {
		t.Fatalf("active=%+v ok=%v", active, ok)
	}

	reg, err := h.setPreviewPort("r", "n", 3000, "web")
	if err != nil || reg.ProxyURL == "" {
		t.Fatalf("setPreviewPort: %v %+v", err, reg)
	}
	ops := h.previewOps.(*fakePreviewOps)
	if len(ops.shown) != 1 || ops.shown[0] != "sb:3000" {
		t.Fatalf("shown=%v", ops.shown)
	}
	if _, err := h.setPreviewPort("r", "n", 0, ""); err == nil {
		t.Fatal("port 0")
	}
	if _, err := h.setPreviewPort("r", "n", 70000, ""); err == nil {
		t.Fatal("port high")
	}
	_ = time.Second
}

func TestPreviewKeepalivePID(t *testing.T) {
	h := NewHost(&memStore{})
	h.SetPreviewSandboxOps(&fakePreviewOps{name: "sb", ok: true, healthy: true, up: "http://10.0.0.1:3000"})
	if _, err := h.setPreviewPort("r", "n", 3000, "web"); err != nil {
		t.Fatal(err)
	}
	if pid := h.PreviewKeepalivePID("r", "n"); pid != 4242 {
		t.Fatalf("keepalive pid=%d", pid)
	}
}

func TestSetPreviewDirectStillShowsDesktopAndSetsDirectURL(t *testing.T) {
	h := NewHost(&memStore{})
	h.SetPreviewSandboxOps(&fakePreviewOps{name: "sb", ok: true, healthy: true, up: "http://10.0.0.8:18081", direct: true})
	useDirectExposure(t, h)
	if _, err := h.setPreviewPort("r", "n", 18081, "web"); err != nil {
		t.Fatal(err)
	}
	ops := h.previewOps.(*fakePreviewOps)
	if len(ops.shown) != 1 || ops.shown[0] != "sb:18081" {
		t.Fatalf("direct mode must still show the app on the desktop: %v", ops.shown)
	}
	active, ok := h.ActivePreview("r", "n")
	if !ok || active.Mode != "direct" || active.DirectURL != "http://10.0.0.8:18081/" {
		t.Fatalf("active=%+v ok=%v", active, ok)
	}
}
