package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

// memStore is a minimal in-memory Store for testing the MCP dispatcher.
type memStore struct {
	data map[string]string // runID|name -> content
	kind map[string]string // runID|name -> kind
	node map[string]string // runID|name -> nodeID
	n    int
}

func (m *memStore) Save(runID, nodeID, name, kind, content string) (string, error) {
	if m.data == nil {
		m.data = map[string]string{}
	}
	if m.kind == nil {
		m.kind = map[string]string{}
	}
	if m.node == nil {
		m.node = map[string]string{}
	}
	key := runID + "|" + name
	m.data[key] = content
	m.kind[key] = kind
	m.node[key] = nodeID
	m.n++
	return "art-test", nil
}

func (m *memStore) kindOf(runID, name string) string {
	if m.kind == nil {
		return ""
	}
	return m.kind[runID+"|"+name]
}
func (m *memStore) Get(runID, name string) (string, bool) {
	c, ok := m.data[runID+"|"+name]
	return c, ok
}
func (m *memStore) List(runID string) []ArtifactInfo {
	var out []ArtifactInfo
	for k, v := range m.data {
		if strings.HasPrefix(k, runID+"|") {
			out = append(out, ArtifactInfo{
				Name: strings.TrimPrefix(k, runID+"|"),
				Node: m.node[k],
				Size: len(v),
			})
		}
	}
	return out
}

func call(t *testing.T, h *Host, runID, token, body string) map[string]any {
	t.Helper()
	status, resp := h.ServeRPC(runID, token, []byte(body))
	if status != 200 || resp == nil {
		t.Fatalf("unexpected status=%d resp=%s for %s", status, resp, body)
	}
	var out map[string]any
	if err := json.Unmarshal(resp, &out); err != nil {
		t.Fatalf("bad json: %v (%s)", err, resp)
	}
	return out
}

func TestMCPDispatcher(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	runID := "run-x"
	tok := grantScope(h, runID)

	// initialize
	init := call(t, h, runID, tok, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	res, _ := init["result"].(map[string]any)
	if res == nil || res["protocolVersion"] != mcpProtocolVersion {
		t.Fatalf("initialize result missing protocolVersion: %v", init)
	}

	// No default tools before an explicit Agent grant.
	list := call(t, h, runID, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools, _ := list["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 0 {
		t.Fatalf("expected no tools, got %d", len(tools))
	}

	h.SetActiveNode(runID, "n1", &models.AgentCapabilities{Tools: []string{"write_artifact", "read_artifact"}}, "")
	wr := call(t, h, runID, tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"design.md","content":"hello"}}}`)
	r := wr["result"].(map[string]any)
	if r["isError"] == true {
		t.Fatalf("write_artifact reported error: %v", r)
	}
	if c, _ := store.Get(runID, "design.md"); c != "hello" {
		t.Fatalf("artifact not stored, got %q", c)
	}

	// read_artifact returns content
	rd := call(t, h, runID, tok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"read_artifact","arguments":{"name":"design.md"}}}`)
	content := rd["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if content != "hello" {
		t.Fatalf("read_artifact got %v", content)
	}

	// notifications/initialized → 202 no body
	if status, resp := h.ServeRPC(runID, tok, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); status != 202 || resp != nil {
		t.Fatalf("notification should be 202/no-body, got %d %s", status, resp)
	}

	// wrong token is unauthorized at the tool layer
	bad := call(t, h, runID, "wrong", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_artifacts","arguments":{}}}`)
	if bad["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError for bad token, got %v", bad)
	}

	// ask_question is clarify-only: rejected on a non-react active node.
	h.SetActiveNode(runID, "n1", capsPlain, "")
	aqBad := call(t, h, runID, tok, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"ask_question","arguments":{"questions":[{"prompt":"选哪个?","options":["A","B"]}]}}}`)
	if aqBad["result"].(map[string]any)["isError"] != true {
		t.Fatalf("ask_question should be rejected on non-react node, got %v", aqBad)
	}

	// On a react node it records the pending questions for the engine to drain.
	h.SetActiveNode(runID, "clarify", capsClarify, "")
	aqOK := call(t, h, runID, tok, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"ask_question","arguments":{"questions":[{"prompt":"选哪个?","options":[{"label":"A"},{"label":"B"}],"allowMultiple":true}]}}}`)
	if aqOK["result"].(map[string]any)["isError"] == true {
		t.Fatalf("ask_question failed on react node: %v", aqOK)
	}
	qs := h.TakePendingQuestions(runID, "clarify")
	if len(qs) != 1 || len(qs[0].Options) != 2 || !qs[0].AllowMultiple || qs[0].ID == "" || qs[0].Options[0].ID == "" {
		t.Fatalf("pending question not recorded as expected: %+v", qs)
	}
	// Draining is destructive.
	if len(h.TakePendingQuestions(runID, "clarify")) != 0 {
		t.Fatalf("pending questions should be cleared after take")
	}
}

func toolText(t *testing.T, resp map[string]any) (string, bool) {
	t.Helper()
	r := resp["result"].(map[string]any)
	txt := r["content"].([]any)[0].(map[string]any)["text"].(string)
	isErr, _ := r["isError"].(bool)
	return txt, isErr
}

func TestSetArtifactPreview(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	runID := "run-preview"
	tok := grantScope(h, runID)

	h.SetActiveNode(runID, "n", capsPlain, "")
	if _, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_artifact_preview","arguments":{"name":"page.html"}}}`)); !isErr {
		t.Fatal("set_artifact_preview on non-react node should fail")
	}

	h.SetActiveNode(runID, "c1", &models.AgentCapabilities{Tools: []string{"write_artifact", "set_artifact_preview"}}, "")
	if _, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_artifact_preview","arguments":{}}}`)); !isErr {
		t.Fatal("set_artifact_preview without name should fail")
	}
	if _, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"set_artifact_preview","arguments":{"name":"missing.html"}}}`)); !isErr {
		t.Fatal("set_artifact_preview for missing artifact should fail")
	}

	call(t, h, runID, tok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"page.html","content":"<html/>","kind":"html"}}}`)
	got := ""
	h.SetArtifactPreviewHook(func(rid, nodeID, name string) error {
		got = rid + "|" + nodeID + "|" + name
		return nil
	})
	txt, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"set_artifact_preview","arguments":{"name":"page.html"}}}`))
	if isErr {
		t.Fatalf("set_artifact_preview should succeed: %s", txt)
	}
	if got != "run-preview|c1|page.html" {
		t.Fatalf("hook got %q", got)
	}

	if _, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"set_artifact_preview","arguments":{"name":"   "}}}`)); !isErr {
		t.Fatal("set_artifact_preview with blank name should fail")
	}

	h.SetArtifactPreviewHook(func(rid, nodeID, name string) error {
		return fmt.Errorf("pin failed")
	})
	if txt, isErr := toolText(t, call(t, h, runID, tok, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"set_artifact_preview","arguments":{"name":"page.html"}}}`)); !isErr {
		t.Fatal("set_artifact_preview should surface hook errors")
	} else if !strings.Contains(txt, "pin failed") {
		t.Fatalf("hook error text=%q", txt)
	}
}

func TestUploadImageArtifactSniffsContent(t *testing.T) {
	store := &memStore{}
	h := NewHost(store)
	runID := "sniff-run"
	tok := grantScope(h, runID)
	h.SetActiveNode(runID, "tst", &models.AgentCapabilities{Tools: []string{"upload_image_artifact"}}, "")

	ok, err := h.UploadImageArtifact(runID, tok, "tst", "shot.png", pngB64())
	if err != nil || ok == "" {
		t.Fatalf("png header should pass: id=%q err=%v", ok, err)
	}
	if got := store.kindOf(runID, "shot.png"); got != "image" {
		t.Fatalf("kind=%q", got)
	}

	_, err = h.UploadImageArtifact(runID, tok, "tst", "page-as-shot.png", htmlB64())
	if err == nil || !strings.Contains(err.Error(), "write_artifact") {
		t.Fatalf("html upload should be rejected with write_artifact hint, got %v", err)
	}

	_, err = h.UploadImageArtifact(runID, tok, "tst", "bad.png", "not-base64!!!")
	if err == nil || !strings.Contains(err.Error(), "base64") {
		t.Fatalf("invalid base64 should be rejected, got %v", err)
	}
}
