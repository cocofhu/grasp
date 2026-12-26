package preview

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
)

func TestSetPreviewGateAndReplace(t *testing.T) {
	svc, _ := newRegistration(t)
	h, tok := previewHost(t, svc)
	register := func(port int, label string) previewtypes.PreviewPort {
		t.Helper()
		text, failed := invokePreview(t, h, tok, map[string]any{"port": port, "label": label})
		if failed || text == "" {
			t.Fatalf("set_preview failed: %s", text)
		}
		return activePreviewOrFail(t, svc, "r1")
	}
	active := register(5173, "前端")
	if active.Port != 5173 || active.Label != "前端" {
		t.Fatalf("unexpected preview: %+v", active)
	}
	if !active.Healthy || active.KeepalivePID != 4242 {
		t.Fatalf("want healthy+detached pid, got %+v", active)
	}
	wantURL := "/preview/r1/5173/"
	if active.ProxyURL != wantURL {
		t.Fatalf("proxy url = %q, want %q", active.ProxyURL, wantURL)
	}
	if strings.Contains(active.ProxyURL, "://") {
		t.Fatalf("proxy url must be relative, got %q", active.ProxyURL)
	}

	if got := register(5173, "Web"); got.Label != "Web" {
		t.Fatalf("replace label: %+v", got)
	}
	if got := register(8080, "管理端"); got.Port != 8080 || got.Label != "管理端" {
		t.Fatalf("replace port: %+v", got)
	}
	h.SetActiveSession("r1", nil)
	if _, failed := invokePreview(t, h, tok, map[string]any{"port": 8081}); !failed {
		t.Fatal("expected set_preview rejected without the grant")
	}
}

func TestArtifactPreviewDoesNotGrantAppPreview(t *testing.T) {
	svc, ops := newRegistration(t)
	h, tok := previewHost(t, svc)
	h.SetActiveSession("r1", &grants.AgentCapabilities{Tools: []string{grants.ToolPinArtifact}})
	if _, failed := invokePreview(t, h, tok, map[string]any{"port": 5006}); !failed || ops.probes != 0 {
		t.Fatal("app preview permitted without set_preview grant")
	}
	if rec, err := svc.ActivePreview("r1"); err != nil || rec != nil {
		t.Fatalf("unexpected registration: %+v %v", rec, err)
	}
}

func TestSetPreviewURLGateAndUpsert(t *testing.T) {
	svc, _ := newRegistration(t)
	h, tok := previewHost(t, svc)
	for _, label := range []string{"Staging", "STG"} {
		const url = "https://staging.example.com:8443/app"
		text, failed := invokePreview(t, h, tok, map[string]any{"url": url, "label": label})
		if failed || !strings.Contains(text, url) {
			t.Fatalf("set_preview url failed: %s", text)
		}
		active := activePreviewOrFail(t, svc, "r1")
		if active.Kind != previewtypes.PreviewPortKindURL || active.URL != url || active.Label != label || !active.Healthy || active.Port != 0 {
			t.Fatalf("unexpected URL preview: %+v", active)
		}
	}
}

func TestSetPreviewInvalidArgumentsKeepPort(t *testing.T) {
	svc, ops := newRegistration(t)
	h, tok := previewHost(t, svc)
	if text, failed := invokePreview(t, h, tok, map[string]any{"port": json.Number("8e3")}); failed {
		t.Fatal(text)
	}
	before := activePreviewOrFail(t, svc, "r1")
	if before.Port != 8000 || ops.probes != 1 {
		t.Fatalf("preview port=%d probes=%d", before.Port, ops.probes)
	}
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"port": json.Number("8000.0000000000000000001")}, "set_preview failed:"},
		{map[string]any{"port": 8080, "url": "https://x.example/"}, "exactly one of port or url"},
		{map[string]any{"label": "x"}, "exactly one of port or url"},
		{map[string]any{"url": "https://x.example/", "path": "/app"}, "path"},
		{map[string]any{"port": 8080, "path": 42}, "path"},
		{map[string]any{"url": "ftp://x.example/"}, "url scheme"},
		{map[string]any{"port": 6091}, "service of the sandbox"},
	} {
		text, failed := invokePreview(t, h, tok, tc.args)
		if !failed || !strings.Contains(text, tc.want) || ops.probes != 1 {
			t.Fatalf("invalid args %v: %q, probes=%d", tc.args, text, ops.probes)
		}
	}
	if text, failed := invokePreview(t, h, tok, map[string]any{"port": 8080, "path": "//other.test/app"}); !failed || !strings.Contains(text, "path") {
		t.Fatalf("invalid path: %s", text)
	}
	if got := activePreviewOrFail(t, svc, "r1"); got != before {
		t.Fatalf("invalid arguments changed registration: %+v", got)
	}
}

func TestSetPreviewUnreachableFails(t *testing.T) {
	fastPreviewProbe(t)
	svc, ops := newRegistration(t)
	ops.failProbes = previewProbeAttempts
	h, tok := previewHost(t, svc)
	if _, failed := invokePreview(t, h, tok, map[string]any{"port": 9}); !failed {
		t.Fatal("expected unreachable set_preview to fail")
	}
	if got, err := svc.ActivePreview("r1"); err != nil || got != nil {
		t.Fatalf("unreachable port registered: %+v %v", got, err)
	}
}

func TestSetPreviewCanceledOrFailedWriteKeepsRegistration(t *testing.T) {
	svc, ops := newRegistration(t)
	h, tok := previewHost(t, svc)
	call := toolapi.Invocation{SessionID: "r1", Token: tok, Arguments: map[string]any{"url": "https://example.test/"}}
	if text, failed := mcptest.Call(t, h, grants.ToolSetPreview, call); failed {
		t.Fatal(text)
	}
	before := activePreviewOrFail(t, svc, "r1")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, args := range []map[string]any{{"port": 8080}, {"url": "https://other.test/"}} {
		call.Arguments = args
		if _, failed := svc.SetPreview(ctx, call); !failed {
			t.Fatal("canceled call succeeded")
		}
	}
	unbind, err := svc.bindDesktop(ops)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unbind)
	if err := svc.db.Exec("CREATE TRIGGER reject_preview BEFORE INSERT ON session_preview_ports BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error; err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{{"port": 8080}, {"url": "https://other.test/"}} {
		if text, failed := invokePreview(t, h, tok, args); !failed || !strings.Contains(text, "write failed") {
			t.Fatalf("failed write: %s", text)
		}
		if got := activePreviewOrFail(t, svc, "r1"); got != before || len(ops.shown) != 0 {
			t.Fatalf("failed write changed registration or desktop: %+v, %v", got, ops.shown)
		}
	}
}

func TestValidatePreviewURL(t *testing.T) {
	cases := []struct {
		in   string
		ok   bool
		want string
	}{
		{"https://staging.example.com:8443/path", true, "https://staging.example.com:8443/path"},
		{"http://127.0.0.1:3000/", true, "http://127.0.0.1:3000/"},
		{"javascript:alert(1)", false, ""},
		{"/relative", false, ""},
		{"ftp://x.example/", false, ""},
	}
	for _, tc := range cases {
		got, err := validatePreviewURL(tc.in)
		if tc.ok {
			if err != nil || got != tc.want {
				t.Fatalf("ValidatePreviewURL(%q) = %q, %v want %q", tc.in, got, err, tc.want)
			}
		} else if err == nil {
			t.Fatalf("ValidatePreviewURL(%q) want error", tc.in)
		}
	}
}

func TestPreviewLockReleasedAfterLastUser(t *testing.T) {
	h := &Service{}
	const key = "sandbox:shared"
	release := h.lockPreviewKey(key)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer h.lockPreviewKey(key)()
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		waiting := h.locks[key].users == 2
		h.mu.Unlock()
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			release()
			t.Fatal("second registration never reached the lock")
		}
		time.Sleep(time.Millisecond)
	}
	release()
	<-done
	if len(h.locks) != 0 {
		t.Fatalf("unused preview locks retained: %d", len(h.locks))
	}
}
