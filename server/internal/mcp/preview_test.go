package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestSetPreviewGateAndReplace(t *testing.T) {
	h := NewHost(&memStore{})
	h.SetPreviewBaseURL("http://app.example.com")
	h.SetPreviewSandboxOps(&fakePreviewOps{name: "sb", ok: true, healthy: true, up: "http://10.0.0.1:5173"})
	tok := grantScope(h, "r1")
	h.SetActiveNode("r1", "preview1", capsPreview, "")

	resp := callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":5173,"label":"前端"}}}`)
	text := previewResultText(t, resp)
	if text == "" || previewTextIsError(text) {
		t.Fatalf("set_preview failed: %s", text)
	}
	if !h.HasHealthyPreview("r1", "preview1") {
		t.Fatal("expected preview port registered")
	}
	active := activePreviewOrFail(t, h, "r1", "preview1")
	if active.Port != 5173 || active.Label != "前端" {
		t.Fatalf("unexpected preview: %+v", active)
	}
	if !active.Healthy || active.KeepalivePID != 4242 {
		t.Fatalf("want healthy+detached pid, got %+v", active)
	}
	wantURL := "/preview/r1/preview1/5173/"
	if active.ProxyURL != wantURL {
		t.Fatalf("proxy url = %q, want %q", active.ProxyURL, wantURL)
	}
	if strings.Contains(active.ProxyURL, "://") {
		t.Fatalf("proxy url must be relative, got %q", active.ProxyURL)
	}

	resp2 := callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":5173,"label":"Web"}}}`)
	if previewTextIsError(previewResultText(t, resp2)) {
		t.Fatal("upsert failed")
	}
	active = activePreviewOrFail(t, h, "r1", "preview1")
	if active.Label != "Web" {
		t.Fatalf("replace label: %+v", active)
	}
	callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":8080,"label":"管理端"}}}`)
	active = activePreviewOrFail(t, h, "r1", "preview1")
	if active.Port != 8080 || active.Label != "管理端" {
		t.Fatalf("replace port: %+v", active)
	}

	h.SetActiveNode("r1", "preview1", capsPlain, "")
	bad := callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":8081}}}`)
	if !previewResultIsError(bad) {
		t.Fatal("expected set_preview rejected without the grant")
	}
}

func TestSetPreviewAllowedOnClarify(t *testing.T) {
	h := NewHost(&memStore{})
	h.SetPreviewSandboxOps(&fakePreviewOps{name: "sb", ok: true, healthy: true, up: "http://10.0.0.1:5006"})
	tok := grantScope(h, "r-clarify")
	h.SetActiveNode("r-clarify", "predev", capsClarify, "")

	resp := callPreviewTool(t, h, "r-clarify", tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":5006,"label":"Demo"}}}`)
	text := previewResultText(t, resp)
	if text == "" || previewTextIsError(text) {
		t.Fatalf("set_preview on clarify failed: %s", text)
	}
	if !h.HasHealthyPreview("r-clarify", "predev") {
		t.Fatal("expected preview port registered on clarify node")
	}
}

func TestWorkflowPreviewFollowsTheSessionAcrossNodes(t *testing.T) {
	host := NewHost(&memStore{})
	host.SetPreviewSandboxOps(&fakePreviewOps{name: "resident", ok: true, healthy: true, up: "http://10.0.0.1:5006"})
	const runID = "workflow-preview"
	token := grantScope(host, runID)
	host.SetWorkflowPreviewScope(func(id string) bool { return id == runID })
	host.SetActiveNode(runID, "clarify", capsClarify, "")
	register := func(port string) {
		response := callPreviewTool(t, host, runID, token, "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"set_preview\",\"arguments\":{\"port\":"+port+"}}}")
		if previewResultIsError(response) {
			t.Fatalf("set_preview failed: %s", previewResultText(t, response))
		}
	}
	register("5006")
	host.SetActiveNode(runID, "implement", capsPreview, "")
	if preview := activePreviewOrFail(t, host, runID, models.SoloNodeID); preview.Port != 5006 {
		t.Fatalf("node switch lost the session preview: %+v", preview)
	}
	register("5007")
	if preview := activePreviewOrFail(t, host, runID, models.SoloNodeID); preview.Port != 5007 || preview.SandboxName != "resident" {
		t.Fatalf("workflow registration did not replace the session preview: %+v", preview)
	}
	for _, node := range []string{"clarify", "implement"} {
		if _, ok := host.ActivePreview(runID, node); ok {
			t.Fatalf("preview was also stored under logical node %s", node)
		}
	}
}

func TestSetPreviewURLGateAndUpsert(t *testing.T) {
	h := NewHost(&memStore{})
	tok := grantScope(h, "r1")
	h.SetActiveNode("r1", "preview1", capsPreview, "")

	resp := callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"set_preview","arguments":{"url":"https://staging.example.com:8443/app","label":"Staging"}}}`)
	text := previewResultText(t, resp)
	if text == "" || previewTextIsError(text) {
		t.Fatalf("set_preview url failed: %s", text)
	}
	if !h.HasHealthyPreview("r1", "preview1") {
		t.Fatal("expected url preview registered")
	}
	active := activePreviewOrFail(t, h, "r1", "preview1")
	if active.Kind != PreviewKindURL || active.URL != "https://staging.example.com:8443/app" {
		t.Fatalf("unexpected url preview: %+v", active)
	}
	if !active.Healthy || active.Port != 0 {
		t.Fatalf("url preview must be healthy with port=0: %+v", active)
	}

	resp2 := callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"set_preview","arguments":{"url":"https://staging.example.com:8443/app","label":"STG"}}}`)
	if previewTextIsError(previewResultText(t, resp2)) {
		t.Fatal("url upsert failed")
	}
	active = activePreviewOrFail(t, h, "r1", "preview1")
	if active.Label != "STG" {
		t.Fatalf("url upsert label: %+v", active)
	}
}

func TestSetPreviewMutualExclusive(t *testing.T) {
	h := NewHost(&memStore{})
	tok := grantScope(h, "r1")
	h.SetActiveNode("r1", "preview1", capsPreview, "")

	both := callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":8080,"url":"https://x.example/"}}}`)
	if !previewResultIsError(both) {
		t.Fatal("expected both port+url to fail")
	}
	neither := callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":21,"method":"tools/call","params":{"name":"set_preview","arguments":{"label":"x"}}}`)
	if !previewResultIsError(neither) {
		t.Fatal("expected neither port nor url to fail")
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
		got, err := ValidatePreviewURL(tc.in)
		if tc.ok {
			if err != nil || got != tc.want {
				t.Fatalf("ValidatePreviewURL(%q) = %q, %v want %q", tc.in, got, err, tc.want)
			}
		} else if err == nil {
			t.Fatalf("ValidatePreviewURL(%q) want error", tc.in)
		}
	}
}

func TestSetPreviewUnreachableFails(t *testing.T) {
	fastPreviewProbe(t)
	h := NewHost(&memStore{})
	h.SetPreviewSandboxOps(&fakePreviewOps{name: "sb", ok: true, healthy: false, up: "http://10.0.0.1:9"})
	tok := grantScope(h, "r1")
	h.SetActiveNode("r1", "preview1", capsPreview, "")
	resp := callPreviewTool(t, h, "r1", tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_preview","arguments":{"port":9}}}`)
	if !previewResultIsError(resp) {
		t.Fatal("expected unreachable set_preview to fail")
	}
	if h.HasHealthyPreview("r1", "preview1") {
		t.Fatal("unreachable port must not count as healthy preview")
	}
}

func callPreviewTool(t *testing.T, h *Host, runID, tok, body string) map[string]any {
	t.Helper()
	_, resp := h.ServeRPC(runID, tok, []byte(body))
	var out map[string]any
	if err := json.Unmarshal(resp, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func previewResultText(t *testing.T, resp map[string]any) string {
	t.Helper()
	r, _ := resp["result"].(map[string]any)
	if r == nil {
		return ""
	}
	content, _ := r["content"].([]any)
	if len(content) == 0 {
		return ""
	}
	m, _ := content[0].(map[string]any)
	return m["text"].(string)
}

func previewResultIsError(resp map[string]any) bool {
	r, _ := resp["result"].(map[string]any)
	return r != nil && r["isError"] == true
}

func previewTextIsError(s string) bool {
	return len(s) >= 5 && (s[:5] == "error" || len(s) >= 18 && s[:18] == "set_preview failed")
}

func activePreviewOrFail(t *testing.T, h *Host, runID, nodeID string) PreviewPort {
	t.Helper()
	p, ok := h.ActivePreview(runID, nodeID)
	if !ok {
		t.Fatalf("no active preview for %s/%s", runID, nodeID)
	}
	return p
}
