package mcp

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
)

// switchPreviewOps is a direct-preview sandbox whose injector can switch ports.
type switchPreviewOps struct {
	*fakePreviewOps
	res         InjectSwitch
	err         error
	switches    []int
	injectOK    bool
	injectCalls []int
	published   []int
	upFor       map[int]string
	switchesRes []InjectSwitch
}

func newSwitchOps(res InjectSwitch) *switchPreviewOps {
	return &switchPreviewOps{
		fakePreviewOps: &fakePreviewOps{name: "sb", ok: true, healthy: true, direct: true, up: "http://10.0.0.8:18081"},
		res:            res,
		injectOK:       true,
		upFor:          map[int]string{18081: "http://10.0.0.8:18081", 3001: "http://10.0.0.8:49153"},
	}
}

func (s *switchPreviewOps) SwitchInjectUpstream(_ context.Context, _ string, port int) (InjectSwitch, error) {
	s.switches = append(s.switches, port)
	if len(s.switchesRes) > 0 {
		res := s.switchesRes[0]
		s.switchesRes = s.switchesRes[1:]
		return res, nil
	}
	if len(s.switches) > 1 {
		return InjectSwitch{Result: InjectReset, PreviewPort: s.res.PreviewPort}, nil
	}
	return s.res, s.err
}

func (s *switchPreviewOps) ProbeInjectUpstream(_ context.Context, _ string, previewPort, want int) bool {
	s.injectCalls = append(s.injectCalls, previewPort*100000+want)
	return s.injectOK
}

func (s *switchPreviewOps) EnsurePublishedPort(_ context.Context, _ string, port int) (string, bool) {
	s.published = append(s.published, port)
	if base, ok := s.upFor[port]; ok {
		return base, true
	}
	base := "http://10.0.0.8:" + strconv.Itoa(49150+port%100)
	s.upFor[port] = base
	return base, true
}

func (s *switchPreviewOps) PreviewUpstream(_ context.Context, _ string, port int) (string, bool) {
	if u, ok := s.upFor[port]; ok {
		return u, true
	}
	return "", false
}

func TestSetPreviewSwitchesInjectorToAppPort(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	store := &memPreviewStore{}
	h.SetPreviewStore(store)
	ops := newSwitchOps(InjectSwitch{Result: InjectSwitched, PreviewPort: 18081})
	h.SetPreviewSandboxOps(ops)
	useDirectExposure(t, h)

	reg, err := h.setPreviewPort("r", "n", 5173, "web")
	if err != nil {
		t.Fatal(err)
	}
	if !reg.Picked || reg.PublicURL != "http://10.0.0.8:18081/" || reg.Note != "" {
		t.Fatalf("reg=%+v", reg)
	}
	if len(ops.switches) != 1 || ops.switches[0] != 5173 {
		t.Fatalf("switches=%v", ops.switches)
	}
	if ops.probes != 0 {
		t.Fatalf("switched path must probe through PREVIEW_PORT, not the app port: ProbeHTTPPort calls=%d", ops.probes)
	}
	if len(ops.injectCalls) != 1 || ops.injectCalls[0] != 18081*100000+5173 {
		t.Fatalf("inject probes=%v", ops.injectCalls)
	}
	if ops.detachChecks != 1 {
		t.Fatalf("detachChecks=%d", ops.detachChecks)
	}
	if len(ops.published) != 1 || ops.published[0] != 18081 {
		t.Fatalf("only PREVIEW_PORT may be published, got %v", ops.published)
	}
	if len(ops.shown) != 1 || ops.shown[0] != "sb:5173" {
		t.Fatalf("desktop must open the app's own port, not PREVIEW_PORT: %v", ops.shown)
	}
	if len(store.ports) != 1 || store.ports[0].Port != 5173 || store.ports[0].Host != "http://10.0.0.8:18081" {
		t.Fatalf("record must keep Port=app and Host=PREVIEW_PORT: %+v", store.ports)
	}
	active := activePreviewOrFail(t, h, "r", "n")
	if active.DirectURL != "http://10.0.0.8:18081/" {
		t.Fatalf("direct url=%+v", active)
	}
}

func TestSetPreviewSwitchProbeFailureResetsInjector(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	ops := newSwitchOps(InjectSwitch{Result: InjectSwitched, PreviewPort: 18081})
	ops.injectOK = false
	h.SetPreviewSandboxOps(ops)

	_, err := h.setPreviewPort("r", "n", 5173, "")
	if err == nil || !strings.Contains(err.Error(), "访问不到") {
		t.Fatalf("err=%v", err)
	}
	if len(ops.switches) != 2 || ops.switches[1] != 18081 {
		t.Fatalf("a failed switch must reset the injector to PREVIEW_PORT: %v", ops.switches)
	}
	if ops.detachChecks != 0 {
		t.Fatalf("detach check must not run, got %d", ops.detachChecks)
	}
}

func TestSetPreviewSwitchAttachedListenerResetsInjector(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	ops := newSwitchOps(InjectSwitch{Result: InjectSwitched, PreviewPort: 18081})
	ops.detachErr = &AttachedListenerError{Port: 5173, PID: 9}
	h.SetPreviewSandboxOps(ops)

	if _, err := h.setPreviewPort("r", "n", 5173, ""); err == nil || !strings.Contains(err.Error(), "还挂在 Agent 的终端里") {
		t.Fatalf("err=%v", err)
	}
	if len(ops.switches) != 2 || ops.switches[1] != 18081 {
		t.Fatalf("switches=%v", ops.switches)
	}
}

func TestSetPreviewSwitchFailureRestoresPreviousInjector(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	store := &memPreviewStore{}
	h.SetPreviewStore(store)
	ops := newSwitchOps(InjectSwitch{Result: InjectSwitched, PreviewPort: 18081})
	ops.switchesRes = []InjectSwitch{
		{Result: InjectSwitched, PreviewPort: 18081},
		{Result: InjectSwitched, PreviewPort: 18081},
	}
	h.SetPreviewSandboxOps(ops)
	if _, err := h.setPreviewPort("r", "n", 5173, "old"); err != nil {
		t.Fatal(err)
	}
	ops.injectOK = false
	if _, err := h.setPreviewPort("r", "n", 4000, "new"); err == nil {
		t.Fatal("failed switch should return an error")
	}
	if len(ops.switches) != 3 || ops.switches[2] != 5173 {
		t.Fatalf("injector rollback switches=%v", ops.switches)
	}
	active := activePreviewOrFail(t, h, "r", "n")
	if active.Port != 5173 || active.Label != "old" {
		t.Fatalf("previous preview was not retained=%+v", active)
	}
}

func TestSetPreviewFailureRestoresStoredSandboxPreviewOfAnotherNode(t *testing.T) {
	fastPreviewProbe(t)
	store := &memPreviewStore{}
	ops := newSwitchOps(InjectSwitch{Result: InjectSwitched, PreviewPort: 18081})
	ops.switchesRes = []InjectSwitch{
		{Result: InjectSwitched, PreviewPort: 18081},
		{Result: InjectSwitched, PreviewPort: 18081},
	}
	first := NewHost(&memStore{})
	first.SetPreviewStore(store)
	first.SetPreviewSandboxOps(ops)
	if _, err := first.setPreviewPort("r", "n", 5173, "old"); err != nil {
		t.Fatal(err)
	}

	// A restarted host only knows the previous node's preview from the store.
	h := NewHost(&memStore{})
	h.SetPreviewStore(store)
	h.SetPreviewSandboxOps(ops)
	ops.injectOK = false
	if _, err := h.setPreviewPort("r", "n2", 4000, "new"); err == nil {
		t.Fatal("failed switch should return an error")
	}
	if len(ops.switches) != 3 || ops.switches[2] != 5173 {
		t.Fatalf("injector rollback switches=%v", ops.switches)
	}
	if active := activePreviewOrFail(t, h, "r", "n"); active.Port != 5173 {
		t.Fatalf("previous preview was not retained=%+v", active)
	}
	if got, ok := h.ActivePreview("r", "n2"); ok {
		t.Fatalf("failed preview registered=%+v", got)
	}
}

func TestSetPreviewSaveFailureRestoresPreviousInjector(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	store := &memPreviewStore{}
	h.SetPreviewStore(store)
	ops := newSwitchOps(InjectSwitch{Result: InjectSwitched, PreviewPort: 18081})
	ops.switchesRes = []InjectSwitch{
		{Result: InjectSwitched, PreviewPort: 18081},
		{Result: InjectSwitched, PreviewPort: 18081},
	}
	h.SetPreviewSandboxOps(ops)
	if _, err := h.setPreviewPort("r", "n", 5173, "old"); err != nil {
		t.Fatal(err)
	}
	store.err = errors.New("store unavailable")
	if _, err := h.setPreviewPort("r", "n", 4000, "new"); err == nil {
		t.Fatal("store failure should return an error")
	}
	if len(ops.switches) != 3 || ops.switches[2] != 5173 {
		t.Fatalf("injector rollback switches=%v", ops.switches)
	}
	active := activePreviewOrFail(t, h, "r", "n")
	if active.Port != 5173 || active.Label != "old" {
		t.Fatalf("previous preview was not retained=%+v", active)
	}
}

func TestSetPreviewReplacesPreviousRegistration(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	store := &memPreviewStore{}
	h.SetPreviewStore(store)
	ops := newSwitchOps(InjectSwitch{Result: InjectSwitched, PreviewPort: 18081})
	h.SetPreviewSandboxOps(ops)

	if _, err := h.setPreviewPort("r", "n", 5173, "old"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.setPreviewPort("r", "n2", 3001, "new"); err != nil {
		t.Fatal(err)
	}
	if len(store.ports) != 1 || store.ports[0].Port != 3001 || store.ports[0].Label != "new" {
		t.Fatalf("store=%+v", store.ports)
	}
	if old, ok := h.ActivePreview("r", "n"); ok {
		t.Fatalf("old sandbox preview=%+v", old)
	}
	active := activePreviewOrFail(t, h, "r", "n2")
	if active.Port != 3001 || active.Label != "new" {
		t.Fatalf("active preview=%+v", active)
	}
}

func TestSetPreviewResetUsesNormalPath(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	ops := newSwitchOps(InjectSwitch{Result: InjectReset, PreviewPort: 18081})
	h.SetPreviewSandboxOps(ops)
	useDirectExposure(t, h)

	reg, err := h.setPreviewPort("r", "n", 18081, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reg.Picked || reg.Note != "" || reg.PublicURL != "http://10.0.0.8:18081/" {
		t.Fatalf("reg=%+v", reg)
	}
	if ops.probes == 0 || len(ops.injectCalls) != 0 {
		t.Fatalf("PREVIEW_PORT itself uses the plain probe: probes=%d inject=%v", ops.probes, ops.injectCalls)
	}
}

func TestSetPreviewBusyKeepsPreviewPortAndExplains(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	ops := newSwitchOps(InjectSwitch{Result: InjectBusy, PreviewPort: 18081})
	h.SetPreviewSandboxOps(ops)

	reg, err := h.setPreviewPort("r", "n", 3001, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if reg.Picked || !strings.Contains(reg.Note, "当前无法切换") || !strings.Contains(reg.Note, "18081") {
		t.Fatalf("reg=%+v", reg)
	}
	if len(ops.published) != 1 || ops.published[0] != 3001 {
		t.Fatalf("busy falls back to today's path: published=%v", ops.published)
	}
}

func TestSetPreviewSwitchErrorFallsBackWithNote(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	ops := newSwitchOps(InjectSwitch{})
	ops.err = errors.New("ssh down")
	ops.upFor[5173] = "http://10.0.0.8:49160"
	h.SetPreviewSandboxOps(ops)
	useDirectExposure(t, h)

	reg, err := h.setPreviewPort("r", "n", 5173, "")
	if err != nil {
		t.Fatal(err)
	}
	if reg.Picked || !strings.Contains(reg.Note, "运行时较旧") || reg.PublicURL != "http://10.0.0.8:49160/" {
		t.Fatalf("reg=%+v", reg)
	}
}

func TestSetPreviewSwitchDeniedAndNoListen(t *testing.T) {
	fastPreviewProbe(t)
	for _, tc := range []struct {
		res  string
		want string
	}{
		{InjectDenied, "沙箱自带的服务"},
		{InjectNoListen, "没有进程在监听"},
	} {
		h := NewHost(&memStore{})
		ops := newSwitchOps(InjectSwitch{Result: tc.res, PreviewPort: 18081})
		h.SetPreviewSandboxOps(ops)
		_, err := h.setPreviewPort("r", "n", 4000, "")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err=%v", tc.res, err)
		}
		if ops.detachChecks != 0 || ops.probes != 0 {
			t.Fatalf("%s: must stop before probe/detach check", tc.res)
		}
	}
}

func TestSetPreviewRejectsSandboxServicePorts(t *testing.T) {
	h := NewHost(&memStore{})
	ops := newSwitchOps(InjectSwitch{Result: InjectSwitched, PreviewPort: 18081})
	h.SetPreviewSandboxOps(ops)
	for _, p := range []int{22, 5900, 6080, 6090, 6091, 6092, 6099, 8744, 8765, 9222, 17980} {
		_, err := h.setPreviewPort("r", "n", p, "")
		if err == nil || !strings.Contains(err.Error(), "沙箱自带的服务") {
			t.Fatalf("port %d: err=%v", p, err)
		}
	}
	if len(ops.switches) != 0 || ops.detachChecks != 0 {
		t.Fatalf("reserved ports must be refused before touching the sandbox: switches=%v detachChecks=%d", ops.switches, ops.detachChecks)
	}
}

func TestPreviewPortReservedDesktopRangeBounds(t *testing.T) {
	for p, want := range map[int]bool{6089: false, 6090: true, 6095: true, 6099: true, 6100: false, 5173: false} {
		if got := previewPortReserved(p); got != want {
			t.Fatalf("port %d reserved=%v want %v", p, got, want)
		}
	}
}

func TestSetPreviewNonDirectNeverSwitches(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	ops := newSwitchOps(InjectSwitch{Result: InjectSwitched, PreviewPort: 18081})
	ops.direct = false
	ops.upFor[5173] = "http://10.0.0.8:49160"
	h.SetPreviewSandboxOps(ops)

	reg, err := h.setPreviewPort("r", "n", 5173, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(ops.switches) != 0 || reg.PublicURL != "" || reg.Note != "" {
		t.Fatalf("switches=%v reg=%+v", ops.switches, reg)
	}
}

func TestPreviewPortResult(t *testing.T) {
	got := previewPortResult(lang.ZH, 5173, PreviewRegistration{ProxyURL: "/preview/r/n/5173/", PublicURL: "http://10.0.0.8:18081/", Picked: true})
	for _, want := range []string{"审批人入口 http://10.0.0.8:18081/(已注入取点脚本)", "http://127.0.0.1:5173/", "你自测也用这个地址", "/preview/r/n/5173/"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q missing %q", got, want)
		}
	}
	got = previewPortResult(lang.ZH, 3001, PreviewRegistration{ProxyURL: "/p/", PublicURL: "http://10.0.0.8:49153/", Note: "busy"})
	if strings.Contains(got, "已注入取点脚本") || !strings.HasSuffix(got, ";注意:busy") {
		t.Fatalf("%q", got)
	}
	got = previewPortResult(lang.ZH, 3000, PreviewRegistration{ProxyURL: "/p/"})
	if strings.Contains(got, "审批人入口") {
		t.Fatalf("non-direct has no public entry: %q", got)
	}
}
