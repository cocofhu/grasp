package mcp

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/i18n"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

type testFileTools struct {
	err      error
	called   string
	session  string
	revision int
}

func (*testFileTools) MaxFileBytes() int64 { return 128 << 20 }
func (f *testFileTools) result(tool, session string) (attachments.ArtifactAttachment, error) {
	f.called, f.session = tool, session
	return attachments.ArtifactAttachment{ArtifactID: "file-1", Revision: 3, Name: "report.pdf", Kind: "pdf", SizeBytes: 20}, f.err
}
func (f *testFileTools) Register(_ context.Context, session string, in attachments.Registration) (attachments.ArtifactAttachment, error) {
	return f.result("register", session)
}
func (f *testFileTools) SendUpload(_ context.Context, session string, _ attachments.Registration, _ string) (attachments.ArtifactAttachment, error) {
	return f.result("send", session)
}
func (f *testFileTools) SendExisting(_ context.Context, session string, ref attachments.FileRef, _, _ string) (attachments.ArtifactAttachment, error) {
	f.revision = ref.Revision
	return f.result("existing", session)
}

type fileMetadataStore struct {
	memStore
	row     attachments.Artifact
	lookups int
}

func (s *fileMetadataStore) LocalArtifact(ctx context.Context, session, id string) (bool, error) {
	owner, ok, err := s.ArtifactSession(ctx, id)
	return ok && owner == session, err
}
func (s *fileMetadataStore) ArtifactSession(_ context.Context, id string) (string, bool, error) {
	s.lookups++
	return s.row.SessionID, id == s.row.ID, nil
}
func (s *fileMetadataStore) CanGetArtifact(_ context.Context, session string, ref attachments.FileRef, _ bool) error {
	if session == s.row.SessionID && ref.ID == s.row.ID && ref.Revision == s.row.Revision {
		return nil
	}
	return attachments.ErrNotFound
}
func (s *fileMetadataStore) DescribeFile(context.Context, attachments.FileRef) (attachments.Artifact, error) {
	row := s.row
	row.SHA256 = strings.Repeat("a", 64)
	return row, nil
}

func TestFileToolsScopeDispatchAndAvailability(t *testing.T) {
	plugintest.Requires(t, "artifact")
	store := &fileMetadataStore{row: attachments.Artifact{ID: "file-1", SessionID: "conversation-files", Name: "report.pdf", Kind: "pdf", Revision: 3}}
	h := newFileHost(store, nil)
	token := grantScope(h, "conversation-files")
	h.SetActiveSession("conversation-files", capsFiles)
	f := &testFileTools{}
	args := map[string]any{"artifact_id": "file-1", "revision": 3, "operation_id": "send"}
	if _, failed := h.runTool(t.Context(), "conversation-files", "bad", "send_artifact", args); !failed {
		t.Fatal("unauthorized call accepted")
	}
	if msg, failed := h.runTool(t.Context(), "conversation-files", token, "send_artifact", args); !failed || msg != "file delivery is unavailable" || len(h.listedTools("conversation-files")) != 0 {
		t.Fatal("missing service accepted", msg)
	}
	h = newFileHost(store, f)
	token = grantScope(h, "conversation-files")
	h.SetActiveSession("conversation-files", capsFiles)
	out, failed := h.runTool(t.Context(), "conversation-files", token, "send_artifact", args)
	if failed || f.called != "existing" || f.session != "conversation-files" || !strings.Contains(out, `"revision":3`) {
		t.Fatalf("out=%s f=%+v failed=%v", out, f, failed)
	}
	for _, args := range []map[string]any{
		{"artifact_id": "file-1", "revision": 3}, {"artifact_id": "file-1", "revision": 3, "operation_id": " "},
		{"artifact_id": "file-1", "revision": 3, "operation_id": "send", "path": "a"},
		{"artifact_id": "file-1", "revision": 3, "operation_id": "send", "name": "a"},
		{"artifact_id": "other", "revision": 3, "operation_id": "send"},
	} {
		if _, failed := h.runTool(t.Context(), "conversation-files", token, "send_artifact", args); !failed {
			t.Fatal("invalid artifact accepted")
		}
	}
	store.row.SessionID = "another-session"
	if _, failed := h.runTool(t.Context(), "conversation-files", token, "send_artifact", args); !failed {
		t.Fatal("cross-session artifact accepted")
	}
	store.row.SessionID = "conversation-files"
	f.err = errors.New("source unavailable")
	if msg, failed := h.runTool(t.Context(), "conversation-files", token, "send_artifact", args); !failed || msg != "send_artifact failed: source unavailable" {
		t.Fatal("source error ignored", msg)
	}
	if _, failed := h.runTool(t.Context(), "conversation-files", token, "unknown", nil); !failed {
		t.Fatal("unknown tool accepted")
	}
	plain := newFileHost(nil, f)
	plainToken := grantScope(plain, "plain")
	plain.SetActiveSession("plain", capsFiles)
	if _, failed := plain.runTool(t.Context(), "plain", plainToken, "send_artifact", args); !failed {
		t.Fatal("missing metadata accepted")
	}
	if len(fileTools(i18n.ZH)) != 2 {
		t.Fatal("missing file tool schemas")
	}
	store.row.SessionID = "conversation-files"
	h.SetActiveSession("conversation-files", &grantsapi.AgentCapabilities{Tools: []string{"get_artifact"}})
	body, failed := h.runTool(t.Context(), "conversation-files", token, "get_artifact", map[string]any{"artifact_id": "file-1", "revision": 3})
	if failed || !strings.Contains(body, `"artifactId":"file-1"`) {
		t.Fatalf("binary read=%s err=%v", body, failed)
	}
}

func TestFileBodiesAreOmittedFromAudit(t *testing.T) {
	h := newToolHost(&memStore{})
	token := grantScope(h, "r")
	h.SetActiveSession("r", capsFiles)
	audited := 0
	h.SetAuditHook(func(_, _ string, args map[string]any, result string, _ bool) {
		audited++
		if strings.Contains(result, "PRIVATE-FILE-BODY") || args["content"] == "PRIVATE-FILE-BODY" {
			t.Error("audit duplicated body")
		}
	})
	call(t, h, "r", token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"register_artifact","arguments":{"name":"report.md","content":"PRIVATE-FILE-BODY"}}}`)
	call(t, h, "r", token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_artifact","arguments":{"artifact_id":"report.md","revision":1}}}`)
	if audited != 2 {
		t.Fatalf("audit calls: %d", audited)
	}
	args := redactToolArgs("register_artifact", map[string]any{"content": "BASE64-IMAGE", "name": "shot.png"})
	if args["content"] == "BASE64-IMAGE" || args["name"] != "shot.png" {
		t.Fatalf("image trace=%v", args)
	}
}

func TestSendArtifactRequiresAnExactRevision(t *testing.T) {
	plugintest.Requires(t, "artifact")
	const sid = "conversation-files"
	files := &testFileTools{}
	h := newFileHost(&fileMetadataStore{row: attachments.Artifact{ID: "file-1", SessionID: sid, Revision: 3}}, files)
	token := grantScope(h, sid)
	h.SetActiveSession(sid, capsFiles)
	invoke := func(extra string) bool {
		t.Helper()
		*files = testFileTools{}
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"send_artifact","arguments":{"artifact_id":"file-1","operation_id":"send"` + extra + `}}}`
		_, failed := toolText(t, call(t, h, sid, token, body))
		return failed
	}
	for extra, want := range map[string]int{
		`,"revision":2,"caption":"selected"`:       2,
		`,"revision":` + strconv.Itoa(math.MaxInt): math.MaxInt,
	} {
		if invoke(extra) || files.called != "existing" || files.revision != want {
			t.Errorf("arguments %s: delivery %+v, want revision %d", extra, files, want)
		}
	}
	for _, extra := range []string{
		"", `,"revision":1.9`, `,"revision":1.00000000000000000001`, `,"revision":0`, `,"revision":-1`,
		`,"revision":9223372036854775808`, `,"revision":1e400`, `,"revision":"2"`, `,"revision":null`,
		`,"revision":false`, `,"Revision":2`, `,"revision":2,"Revision":1`, `,"caption":null`,
	} {
		if !invoke(extra) || files.called != "" {
			t.Errorf("invalid arguments %s sent a file: %+v", extra, files)
		}
	}
}

func TestFileToolParametersMustMatchDeclaredStrings(t *testing.T) {
	plugintest.Requires(t, "artifact")
	files := &testFileTools{}
	h := newFileHost(&memStore{}, files)
	token := grantScope(h, "files")
	h.SetActiveSession("files", capsFiles)
	for _, tool := range []string{"register_artifact", "send_artifact"} {
		for _, args := range []map[string]any{
			{"path": nil}, {"path": 7}, {"path": " "}, {"path": "ok", "name": false}, {"path": "ok", "caption": 42}, {"path": "ok", "unsupported": true},
		} {
			if _, failed := h.runTool(t.Context(), "files", token, tool, args); !failed || files.called != "" {
				t.Fatalf("%s accepted %v", tool, args)
			}
		}
	}
}

func TestHistoryAndFileProvidersAreIndependent(t *testing.T) {
	const id = "conversation-files"
	for _, tc := range []struct {
		name    string
		history *conversationHistoryFake
		files   toolregistry.ArtifactFiles
	}{
		{"both", &conversationHistoryFake{}, &testFileTools{}},
		{"history only", &conversationHistoryFake{}, nil},
		{"files only", nil, &testFileTools{}},
		{"neither", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newToolHostWithProviders(&fileMetadataStore{row: attachments.Artifact{ID: "report", SessionID: id}}, tc.files, tc.history)
			token := grantScope(h, id)
			h.SetActiveSession(id, &grantsapi.AgentCapabilities{Tools: []string{"get_history", "send_artifact"}})
			listed := map[string]bool{}
			for _, item := range h.listedTools(id) {
				listed[item["name"].(string)] = true
			}
			wantFiles := tc.files != nil && plugintest.Selected("artifact")
			if listed["get_history"] != (tc.history != nil) || listed["send_artifact"] != wantFiles {
				t.Fatalf("listed tools: %v", listed)
			}
			if text, failed := h.runTool(t.Context(), id, token, "get_history", nil); failed != (tc.history == nil) {
				t.Fatalf("get_history: %s", text)
			}
			if text, failed := h.runTool(t.Context(), id, token, "send_artifact", map[string]any{"artifact_id": "report", "revision": 1, "operation_id": "A"}); failed == wantFiles {
				t.Fatalf("send_artifact: %s", text)
			}
		})
	}
}

func TestFileDeliveryRechecksBearerAfterGrantLookup(t *testing.T) {
	plugintest.Requires(t, "artifact")
	const id = "current"
	store := &fileMetadataStore{row: attachments.Artifact{ID: "report", SessionID: id, Revision: 1}}
	files := &testFileTools{}
	h := newFileHost(store, files)
	token := grantScope(h, id)
	if err := h.SetSessionSource(func(session string) (*grantsapi.AgentCapabilities, bool) {
		grantScope(h, session)
		return capsFiles, true
	}); err != nil {
		t.Fatal(err)
	}
	text, failed := h.runTool(t.Context(), id, token, "send_artifact", map[string]any{"artifact_id": "report", "revision": 1, "operation_id": "A"})
	if !failed || text != ErrUnauthorized.Error() || store.lookups != 0 || files.called != "" {
		t.Fatalf("stale bearer: %q, lookups=%d, delivery=%q", text, store.lookups, files.called)
	}
}
