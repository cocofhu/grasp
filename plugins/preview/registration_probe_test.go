package preview

import (
	"errors"
	"strings"
	"testing"
	"time"

	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/preview/settings"
	sandbox "github.com/cocofhu/grasp/plugins/sandbox/settings"
)

func fastPreviewProbe(t *testing.T) {
	t.Helper()
	prev := previewProbeInterval
	previewProbeInterval = time.Millisecond
	t.Cleanup(func() { previewProbeInterval = prev })
}

func TestSetPreviewProbesBeforeDetachCheck(t *testing.T) {
	fastPreviewProbe(t)
	svc, ops := newRegistration(t)
	ops.failProbes = 2
	if _, err := svc.setPreviewPort(t.Context(), "r", 3000, "", ""); err != nil {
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
	svc, ops := newRegistration(t)
	ops.failProbes = previewProbeAttempts
	ops.listenErr = errors.New("unavailable")
	_, err := svc.setPreviewPort(t.Context(), "r", 3000, "", "")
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
			svc, ops := newRegistration(t)
			ops.failProbes = previewProbeAttempts
			ops.up, ops.listenOutput, ops.listenErr = tc.up, strings.Join(tc.addrs, "\n"), tc.err
			_, err := svc.setPreviewPort(t.Context(), "r", 3000, "", "")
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
	svc, ops := newRegistration(t)
	ops.detachErr = errors.New("preview: cannot see the process listening on port 3000 (exit status 1)")
	_, err := svc.setPreviewPort(t.Context(), "r", 3000, "", "")
	if err == nil || !strings.Contains(err.Error(), "cannot see the process") || !strings.Contains(err.Error(), "可以访问") {
		t.Fatalf("check failure should keep the script reason: %v", err)
	}
}

func TestSetPreviewRefusesListenerAttachedToAgent(t *testing.T) {
	fastPreviewProbe(t)
	svc, ops := newRegistration(t)
	attached := &AttachedListenerError{Port: 3000, PID: 41, Cwd: "/root/workspace", Cmd: "npm run dev"}
	ops.detachOutput = "ATTACHED pid=41\nCWD /root/workspace\nCMD npm run dev"
	_, err := svc.setPreviewPort(t.Context(), "r", 3000, "", "")
	if err == nil || err.Error() != attached.Error() {
		t.Fatalf("the Agent must get the relaunch hint verbatim: %v", err)
	}
	for _, want := range []string{"本轮结束时会被一起关掉", "kill 41;", "(cd /root/workspace && setsid nohup npm run dev </dev/null >/tmp/preview-3000.log 2>&1 &)"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("hint missing %q: %s", want, err)
		}
	}
	if rec, err := svc.ActivePreview("r"); err != nil || rec != nil {
		t.Fatalf("attached listener registered: %+v, %v", rec, err)
	}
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

func TestActivePreviewUsesSharedStore(t *testing.T) {
	svc, ops := newRegistration(t)
	other := New(svc.db, nil, Options{})
	if err := other.ReplacePreview(t.Context(), previewtypes.PreviewPort{SessionID: "r", Port: 1}); err != nil {
		t.Fatal(err)
	}
	if active := activePreviewOrFail(t, svc, "r"); active.Port != 1 {
		t.Fatalf("persisted registration not visible: %+v", active)
	}
	unbind, err := svc.bindDesktop(ops)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unbind)
	if _, err := svc.bindDesktop(ops); err == nil {
		t.Fatal("duplicate desktop binding")
	}
	reg, err := svc.setPreviewPort(t.Context(), "r", 3000, "web", "")
	if err != nil || reg.ProxyURL == "" {
		t.Fatalf("setPreviewPort: %v %+v", err, reg)
	}
	if err := other.ReplacePreview(t.Context(), previewtypes.PreviewPort{SessionID: "r", Port: 3001}); err != nil {
		t.Fatal(err)
	}
	if active := activePreviewOrFail(t, svc, "r"); active.Port != 3001 {
		t.Fatalf("another controller replaced the preview: %+v", active)
	}
	if len(ops.shown) != 1 || ops.shown[0] != "sb:3000/" {
		t.Fatalf("shown=%v", ops.shown)
	}
	if _, err := svc.setPreviewPort(t.Context(), "r", 0, "", ""); err == nil {
		t.Fatal("port 0")
	}
	if _, err := svc.setPreviewPort(t.Context(), "r", 70000, "", ""); err == nil {
		t.Fatal("port high")
	}
}

func TestSetPreviewDirectStillShowsDesktopAndSetsDirectURL(t *testing.T) {
	svc, ops := newRegistration(t)
	ops.direct = true
	unbind, err := svc.bindDesktop(ops)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unbind)
	svc.opts.Policy, _, err = NewPolicy(settings.PolicyOptions{
		PublicAdvertise: "https://grasp.example.com", Connections: []sandbox.PreviewConnection{{BaseURL: "https://apps.other.test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.setPreviewPort(t.Context(), "r", 18081, "web", "/demo?x=1"); err != nil {
		t.Fatal(err)
	}
	if len(ops.shown) != 1 || ops.shown[0] != "sb:18081/demo?x=1" {
		t.Fatalf("direct mode must still show the app on the desktop: %v", ops.shown)
	}
	active := activePreviewOrFail(t, svc, "r")
	if active.Mode != previewtypes.PreviewModeDirect || active.ExposeKey == "" || active.DirectURL != "https://"+active.ExposeKey+".apps.other.test/demo?x=1" {
		t.Fatalf("active=%+v", active)
	}
}
