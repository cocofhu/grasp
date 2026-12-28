package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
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
	return key, nil
}

func (m *memStore) Get(_ context.Context, sessionID, name string) (string, bool) {
	c, ok := m.data[sessionID+"|"+name]
	return c, ok
}
func (m *memStore) ReadablePage(_ context.Context, sessionID string, _ attachments.SessionQuery) ([]attachments.Artifact, string, error) {
	var out []attachments.Artifact
	for k, v := range m.data {
		if strings.HasPrefix(k, sessionID+"|") {
			out = append(out, attachments.Artifact{ID: k, Revision: 1, Name: strings.TrimPrefix(k, sessionID+"|"), SizeBytes: len(v), Local: true})
		}
	}
	return out, "", nil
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
	var saved interactionRecorder
	h := saved.host(store)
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
		h.SetActiveSession(sessionID, &grantsapi.AgentCapabilities{Tools: []string{"register_artifact", "get_artifact"}})
		wr := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"register_artifact","arguments":{"name":"design.md","content":"hello"}}}`)
		if _, failed := toolText(t, wr); !failed {
			t.Fatal("accepted inline bytes")
		}
		if _, err := store.Save(t.Context(), sessionID, "design.md", "markdown", "hello"); err != nil {
			t.Fatal(err)
		}
		if c, _ := store.Get(t.Context(), sessionID, "design.md"); c != "hello" {
			t.Fatalf("artifact not stored, got %q", c)
		}

		// The platform returns only pinned metadata. File bytes stay out of JSON.
		rd := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_artifact","arguments":{"artifact_id":"session-x|design.md","revision":1}}}`)
		content := rd["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
		if text := content.(string); !strings.Contains(text, fmt.Sprintf("%x", sha256.Sum256([]byte("hello")))) || strings.Contains(text, "hello") {
			t.Fatalf("get_artifact got %v", content)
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
	h.SetActiveSession(sessionID, capsClarify)
	aqOK := call(t, h, sessionID, tok, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"ask_question","arguments":{"questions":[{"prompt":"选哪个?","options":[{"label":"A"},{"label":"B"}],"allowMultiple":true}]}}}`)
	if aqOK["result"].(map[string]any)["isError"] == true {
		t.Fatalf("ask_question failed with the grant: %v", aqOK)
	}
	if saved.calls != 1 || saved.sessionID != sessionID || saved.token != tok || saved.forms != nil {
		t.Fatalf("wrong interaction: %+v", saved)
	}
	qs := saved.questions
	if len(qs) != 1 || len(qs[0].Options) != 2 || !qs[0].AllowMultiple || qs[0].ID == "" || qs[0].Options[0].ID == "" {
		t.Fatalf("pending question not recorded as expected: %+v", qs)
	}
	saved.err = fmt.Errorf("closed")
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

func (*memStore) ShareArtifact(context.Context, string, string, string, attachments.FileRef, bool) error {
	return attachments.ErrNotFound
}
func (*memStore) OpenSessionFile(context.Context, string, attachments.FileRef) (attachments.File, error) {
	return attachments.File{}, attachments.ErrNotFound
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
	store := &memStore{}
	h := newToolHost(store)
	token := grantScope(h, session)
	h.SetActiveSession(session, &grantsapi.AgentCapabilities{Tools: []string{"register_artifact", "get_artifact"}})
	for _, name := range []string{"report.html", " report.html", "report.html "} {
		if _, err := store.Save(t.Context(), session, name, "html", name); err != nil {
			t.Fatal(err)
		}
		var got struct{ Name string }
		if body, bad := h.runTool(t.Context(), session, token, "get_artifact", map[string]any{"artifact_id": session + "|" + name, "revision": 1}); bad || json.Unmarshal([]byte(body), &got) != nil || got.Name != name {
			t.Fatalf("read %q: %q", name, body)
		}
	}
	if _, bad := h.runTool(t.Context(), session, token, "get_artifact", map[string]any{"artifact_id": session + "| report.html ", "revision": 1}); !bad {
		t.Error("missing exact match selected a different file")
	}
}

func (m *memStore) CanGetArtifact(_ context.Context, session string, ref attachments.FileRef, _ bool) error {
	if _, ok := m.data[ref.ID]; !ok || !strings.HasPrefix(ref.ID, session+"|") || ref.Revision != 1 {
		return attachments.ErrNotFound
	}
	return nil
}
func (m *memStore) DescribeFile(_ context.Context, ref attachments.FileRef) (attachments.Artifact, error) {
	body := m.data[ref.ID]
	_, name, _ := strings.Cut(ref.ID, "|")
	return attachments.Artifact{ID: ref.ID, Revision: ref.Revision, Name: name, SizeBytes: len(body), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}, nil
}
func (*memStore) OpenFile(context.Context, attachments.FileRef) (attachments.File, error) {
	return attachments.File{}, attachments.ErrNotFound
}
func (*memStore) LocalArtifact(context.Context, string, string) (bool, error) { return false, nil }
func (*memStore) ArtifactSession(context.Context, string) (string, bool, error) {
	return "", false, nil
}

func TestQuestionKeysReservedBeforeStoring(t *testing.T) {
	var recorder interactionRecorder
	h := recorder.host(nil)
	const session = "reply"
	tok := grantScope(h, session)
	h.SetActiveSession(session, capsClarify)
	for _, ids := range [][2]string{{"q2", ""}, {"", "q1"}} {
		questions := []any{
			map[string]any{"id": ids[0], "prompt": "First", "options": []any{"A", map[string]any{"id": "o1", "label": "B"}}},
			map[string]any{"id": ids[1], "prompt": "Second", "options": []any{map[string]any{"id": "o2", "label": "C"}, "D"}},
		}
		if msg, failed := h.runTool(t.Context(), session, tok, "ask_question", map[string]any{"questions": questions}); failed || len(recorder.questions) != 2 || recorder.questions[0].ID == recorder.questions[1].ID {
			t.Fatalf("invalid question set: %s %+v", msg, recorder.questions)
		}
		for i, q := range recorder.questions {
			if q.ID == "" || ids[i] != "" && ids[i] != q.ID || len(q.Options) != 2 || q.Options[0].ID == q.Options[1].ID {
				t.Fatalf("question or option ID collision: %+v", q)
			}
		}
	}
	for _, questions := range [][]any{
		{map[string]any{"id": "q", "prompt": "A", "options": []any{"X"}}, map[string]any{"id": "q", "prompt": "B", "options": []any{"Y"}}},
		{map[string]any{"prompt": "A", "options": []any{map[string]any{"label": "A", "id": "x"}, map[string]any{"label": "B", "id": "x"}}}},
	} {
		recorder.questions = nil
		if msg, failed := h.runTool(t.Context(), session, tok, "ask_question", map[string]any{"questions": questions}); !failed || recorder.questions != nil {
			t.Fatalf("duplicate keys accepted: %s %+v", msg, recorder.questions)
		}
	}
}
