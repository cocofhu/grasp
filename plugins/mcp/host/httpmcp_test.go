package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/message"
)

// memStore is a minimal in-memory Store for testing the MCP dispatcher.
type memStore struct {
	data map[string]string // sessionID|name -> content
	kind map[string]string // sessionID|name -> kind
	n    int
}

func (m *memStore) Save(_ context.Context, sessionID, name, kind, content string) (string, error) {
	if m.data == nil {
		m.data = map[string]string{}
	}
	if m.kind == nil {
		m.kind = map[string]string{}
	}
	key := sessionID + "|" + name
	m.data[key] = content
	m.kind[key] = kind
	m.n++
	return "art-test", nil
}

func (m *memStore) kindOf(sessionID, name string) string {
	if m.kind == nil {
		return ""
	}
	return m.kind[sessionID+"|"+name]
}
func (m *memStore) Get(_ context.Context, sessionID, name string) (string, bool) {
	c, ok := m.data[sessionID+"|"+name]
	return c, ok
}
func (m *memStore) List(_ context.Context, sessionID string) ([]attachments.Info, error) {
	var out []attachments.Info
	for k, v := range m.data {
		if strings.HasPrefix(k, sessionID+"|") {
			out = append(out, attachments.Info{
				Name: strings.TrimPrefix(k, sessionID+"|"),
				Size: len(v),
			})
		}
	}
	return out, nil
}

func call(t *testing.T, h *Host, sessionID, token, body string) map[string]any {
	t.Helper()
	status, resp := h.ServeRPC(sessionID, token, []byte(body))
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
	h := newToolHost(store)
	sessionID := "session-x"
	tok := grantScope(h, sessionID)

	// initialize
	init := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	res, _ := init["result"].(map[string]any)
	if res == nil || res["protocolVersion"] != mcpProtocolVersion {
		t.Fatalf("initialize result missing protocolVersion: %v", init)
	}

	// No default tools before an explicit Agent grant.
	list := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools, _ := list["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 0 {
		t.Fatalf("expected no tools, got %d", len(tools))
	}

	if plugintest.Selected("artifact") {
		h.SetActiveSession(sessionID, &grantsapi.AgentCapabilities{Tools: []string{"write_artifact", "read_artifact"}})
		wr := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"design.md","content":"hello"}}}`)
		r := wr["result"].(map[string]any)
		if r["isError"] == true {
			t.Fatalf("write_artifact reported error: %v", r)
		}
		if c, _ := store.Get(t.Context(), sessionID, "design.md"); c != "hello" {
			t.Fatalf("artifact not stored, got %q", c)
		}

		// read_artifact returns content
		rd := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"read_artifact","arguments":{"name":"design.md"}}}`)
		content := rd["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
		if content != "hello" {
			t.Fatalf("read_artifact got %v", content)
		}

	}
	// notifications/initialized → 202 no body
	if status, resp := h.ServeRPC(sessionID, tok, []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); status != 202 || resp != nil {
		t.Fatalf("notification should be 202/no-body, got %d %s", status, resp)
	}

	// wrong token is unauthorized at the tool layer
	bad := call(t, h, sessionID, "wrong", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"list_artifacts","arguments":{}}}`)
	if bad["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError for bad token, got %v", bad)
	}

	// ask_question is clarify-only: rejected on a session without the grant.
	h.SetActiveSession(sessionID, capsPlain)
	aqBad := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"ask_question","arguments":{"questions":[{"prompt":"选哪个?","options":["A","B"]}]}}}`)
	if aqBad["result"].(map[string]any)["isError"] != true {
		t.Fatalf("ask_question should be rejected without the grant, got %v", aqBad)
	}

	// Success requires a durable write scoped to the authenticated session.
	var qs []message.ReactQuestion
	h.StoreInteraction = func(_ context.Context, id string, questions []message.ReactQuestion, forms []message.ReactForm) error {
		if id != sessionID || forms != nil {
			t.Fatalf("wrong interaction %q: %+v", id, forms)
		}
		qs = questions
		return nil
	}
	h.SetActiveSession(sessionID, capsClarify)
	aqOK := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"ask_question","arguments":{"questions":[{"prompt":"选哪个?","options":[{"label":"A"},{"label":"B"}],"allowMultiple":true}]}}}`)
	if aqOK["result"].(map[string]any)["isError"] == true {
		t.Fatalf("ask_question failed with the grant: %v", aqOK)
	}
	if len(qs) != 1 || len(qs[0].Options) != 2 || !qs[0].AllowMultiple || qs[0].ID == "" || qs[0].Options[0].ID == "" {
		t.Fatalf("pending question not recorded as expected: %+v", qs)
	}
	h.StoreInteraction = func(context.Context, string, []message.ReactQuestion, []message.ReactForm) error {
		return fmt.Errorf("closed")
	}
	if _, failed := h.runTool(t.Context(), sessionID, tok, "ask_question", map[string]any{"questions": []any{map[string]any{"prompt": "Choose?", "options": []any{"x", "y"}}}}); !failed {
		t.Fatal("acknowledged rejected prompts")
	}
}

func toolText(t *testing.T, resp map[string]any) (string, bool) {
	t.Helper()
	r := resp["result"].(map[string]any)
	txt := r["content"].([]any)[0].(map[string]any)["text"].(string)
	isErr, _ := r["isError"].(bool)
	return txt, isErr
}

func (*memStore) PinArtifact(context.Context, string, string, attachments.FileRef) error {
	return attachments.ErrNotFound
}

type pinStore struct {
	memStore
	got              attachments.FileRef
	sessionID, token string
	err              error
}

func (s *pinStore) PinArtifact(_ context.Context, sessionID, token string, ref attachments.FileRef) error {
	s.sessionID, s.token, s.got = sessionID, token, ref
	return s.err
}

func TestPinArtifact(t *testing.T) {
	plugintest.Requires(t, "artifact")
	store := &pinStore{}
	h := newToolHost(store)
	const session = "session-pin"
	token := grantScope(h, session)
	pin := func(args string) (string, bool) {
		t.Helper()
		return toolText(t, call(t, h, session, token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pin_artifact","arguments":`+args+`}}`))
	}

	h.SetActiveSession(session, capsPreview)
	if _, failed := pin(`{"artifact_id":"a"}`); !failed {
		t.Fatal("an app preview grant allowed pinning a file")
	}
	h.SetActiveSession(session, &grantsapi.AgentCapabilities{Tools: []string{grantsapi.ToolPinArtifact}})
	for _, args := range []string{
		`{}`, `{"name":"a"}`, `{"artifact_id":null}`, `{"artifact_id":1}`, `{"artifact_id":" "}`,
		`{"artifact_id":"a","caption":""}`, `{"artifact_id":"a","session_id":"other"}`,
		`{"artifact_id":"a","revision":null}`, `{"artifact_id":"a","revision":-1}`,
		`{"artifact_id":"a","revision":0}`, `{"artifact_id":"a","revision":"1"}`,
		`{"artifact_id":"a","revision":1.5}`, `{"artifact_id":"a","revision":9223372036854775808}`,
	} {
		if _, failed := pin(args); !failed {
			t.Errorf("accepted %s", args)
		}
	}
	if store.sessionID != "" {
		t.Fatal("invalid or ungranted call reached the store")
	}
	for args, want := range map[string]attachments.FileRef{
		`{"artifact_id":"a"}`:              {ID: "a"},
		`{"artifact_id":"b","revision":2}`: {ID: "b", Revision: 2},
	} {
		text, failed := pin(args)
		var got attachments.FileRef
		if failed || json.Unmarshal([]byte(text), &got) != nil || got != want || store.got != want || store.sessionID != session || store.token != token {
			t.Fatalf("pin(%s) = %s, stored %+v", args, text, store.got)
		}
	}
	store.err = fmt.Errorf("pin failed")
	if text, failed := pin(`{"artifact_id":"a"}`); !failed || !strings.Contains(text, "pin failed") {
		t.Fatalf("store error: %s", text)
	}
}

func TestReadAndWriteUseTheExactArtifactName(t *testing.T) {
	plugintest.Requires(t, "artifact")
	const session = "session-preview"
	h := newToolHost(&memStore{})
	token := grantScope(h, session)
	h.SetActiveSession(session, &grantsapi.AgentCapabilities{Tools: []string{"write_artifact", "read_artifact"}})
	for _, name := range []string{"report.html", " report.html", "report.html "} {
		if msg, bad := h.runTool(t.Context(), session, token, "write_artifact", map[string]any{"name": name, "content": name}); bad {
			t.Fatal(msg)
		}
		if body, bad := h.runTool(t.Context(), session, token, "read_artifact", map[string]any{"name": name}); bad || body != name {
			t.Fatalf("read %q: %q", name, body)
		}
	}
	if _, bad := h.runTool(t.Context(), session, token, "read_artifact", map[string]any{"name": " report.html "}); !bad {
		t.Error("missing exact match selected a different file")
	}
}

func TestUploadImageArtifactSniffsContent(t *testing.T) {
	plugintest.Requires(t, "artifact")
	store := &memStore{}
	h := newToolHost(store)
	sessionID := "sniff-session"
	tok := grantScope(h, sessionID)
	h.SetActiveSession(sessionID, &grantsapi.AgentCapabilities{Tools: []string{"upload_image_artifact"}})

	upload := func(name, body string) (string, bool) {
		return h.runTool(t.Context(), sessionID, tok, "upload_image_artifact", map[string]any{"name": name, "content": body})
	}
	if out, failed := upload("shot.png", pngB64()); failed || !strings.Contains(out, "art-test") {
		t.Fatalf("png header should pass: %q", out)
	}
	if got := store.kindOf(sessionID, "shot.png"); got != "image" {
		t.Fatalf("kind=%q", got)
	}
	if out, failed := upload(" shot.png", pngB64()); failed || store.kindOf(sessionID, " shot.png") != "image" {
		t.Fatalf("image name was not preserved: %q", out)
	}
	if out, failed := upload("page-as-shot.png", htmlB64()); !failed || !strings.Contains(out, "write_artifact") {
		t.Fatalf("html upload should be rejected with write_artifact hint, got %v", out)
	}
	if out, failed := upload("bad.png", "not-base64!!!"); !failed || !strings.Contains(out, "base64") {
		t.Fatalf("invalid base64 should be rejected, got %v", out)
	}
}

func (m *memStore) GetRecord(ctx context.Context, sessionID, name string) (attachments.Artifact, bool, error) {
	content, found := m.Get(ctx, sessionID, name)
	return attachments.Artifact{Content: content}, found, nil
}
func (*memStore) ArtifactSession(context.Context, string) (string, bool, error) {
	return "", false, nil
}

func TestQuestionKeysReservedBeforeStoring(t *testing.T) {
	h := newToolHost(&memStore{})
	const session = "reply"
	tok := grantScope(h, session)
	h.SetActiveSession(session, capsClarify)
	var saved []message.ReactQuestion
	h.StoreInteraction = func(_ context.Context, _ string, qs []message.ReactQuestion, _ []message.ReactForm) error {
		saved = qs
		return nil
	}
	for _, ids := range [][2]string{{"q2", ""}, {"", "q1"}} {
		questions := []any{
			map[string]any{"id": ids[0], "prompt": "First", "options": []any{"A", map[string]any{"id": "o1", "label": "B"}}},
			map[string]any{"id": ids[1], "prompt": "Second", "options": []any{map[string]any{"id": "o2", "label": "C"}, "D"}},
		}
		if msg, failed := h.runTool(t.Context(), session, tok, "ask_question", map[string]any{"questions": questions}); failed || len(saved) != 2 || saved[0].ID == saved[1].ID {
			t.Fatalf("invalid question set: %s %+v", msg, saved)
		}
		for i, q := range saved {
			if q.ID == "" || ids[i] != "" && ids[i] != q.ID || len(q.Options) != 2 || q.Options[0].ID == q.Options[1].ID {
				t.Fatalf("question or option ID collision: %+v", q)
			}
		}
	}
	for _, questions := range [][]any{
		{map[string]any{"id": "q", "prompt": "A", "options": []any{"X"}}, map[string]any{"id": "q", "prompt": "B", "options": []any{"Y"}}},
		{map[string]any{"prompt": "A", "options": []any{map[string]any{"label": "A", "id": "x"}, map[string]any{"label": "B", "id": "x"}}}},
	} {
		saved = nil
		if msg, failed := h.runTool(t.Context(), session, tok, "ask_question", map[string]any{"questions": questions}); !failed || saved != nil {
			t.Fatalf("duplicate keys accepted: %s %+v", msg, saved)
		}
	}
}
