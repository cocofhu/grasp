package mcp

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/kernel/i18n"
)

func TestSetPreviewRejectsSandboxServicePorts(t *testing.T) {
	h := newToolHost(&memStore{})
	ops := &fakePreviewOps{name: "sb", ok: true, healthy: true, direct: true}
	h.SetPreviewSandboxOps(ops)
	for _, p := range []int{22, 5900, 6080, 6090, 6091, 6092, 6099, 8744, 8765, 9222, 9223, 17980} {
		_, err := h.setPreviewPort(t.Context(), "r", p, "", "")
		if err == nil || !strings.Contains(err.Error(), "沙箱自带的服务") {
			t.Fatalf("port %d: err=%v", p, err)
		}
	}
	if ops.detachChecks != 0 {
		t.Fatalf("reserved ports must be refused before touching the sandbox: detachChecks=%d", ops.detachChecks)
	}
}

func TestPreviewPortReservedDesktopRangeBounds(t *testing.T) {
	for p, want := range map[int]bool{6089: false, 6090: true, 6095: true, 6099: true, 6100: false, 5173: false} {
		if got := previewPortReserved(p); got != want {
			t.Fatalf("port %d reserved=%v want %v", p, got, want)
		}
	}
}

func TestPreviewPortResult(t *testing.T) {
	got := previewPortResult(i18n.ZH, PreviewRegistration{ProxyURL: "/preview/r/5173/", PublicURL: "http://10.0.0.8:18081/", Picked: true, DesktopURL: "http://127.0.0.1:5173/"})
	for _, want := range []string{"审批人入口 http://10.0.0.8:18081/(已注入取点脚本)", "http://127.0.0.1:5173/", "你自测也用这个地址", "/preview/r/5173/"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q missing %q", got, want)
		}
	}
	got = previewPortResult(i18n.ZH, PreviewRegistration{ProxyURL: "/p/", PublicURL: "http://10.0.0.8:49153/", Note: "busy"})
	if strings.Contains(got, "已注入取点脚本") || !strings.HasSuffix(got, ";注意:busy") {
		t.Fatalf("%q", got)
	}
	got = previewPortResult(i18n.ZH, PreviewRegistration{ProxyURL: "/p/"})
	if strings.Contains(got, "审批人入口") || strings.Contains(got, "127.0.0.1:3000") {
		t.Fatalf("non-direct has no public entry: %q", got)
	}
}
