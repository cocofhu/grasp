package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/kernel/i18n"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

type testFileTools struct {
	err     error
	called  string
	session string
}

func (f *testFileTools) result(tool, session string) (attachments.ArtifactAttachment, error) {
	f.called, f.session = tool, session
	return attachments.ArtifactAttachment{ArtifactID: "file-1", Revision: 3, Name: "report.pdf", Kind: "pdf", SizeBytes: 20}, f.err
}
func (f *testFileTools) Import(_ context.Context, session, _, _ string) (attachments.ArtifactAttachment, error) {
	return f.result("import", session)
}
func (f *testFileTools) SendFile(_ context.Context, session, _, _, _ string) (attachments.ArtifactAttachment, error) {
	return f.result("send", session)
}
func (f *testFileTools) SendExisting(_ context.Context, session, _ string, _ int, _ string) (attachments.ArtifactAttachment, error) {
	return f.result("existing", session)
}

type fileMetadataStore struct {
	memStore
	row attachments.Artifact
}

func (s *fileMetadataStore) GetByID(_ context.Context, id string) (attachments.Artifact, bool) {
	return s.row, id == s.row.ID
}
func (s *fileMetadataStore) GetRecord(_ context.Context, session, name string) (attachments.Artifact, bool) {
	return s.row, session == s.row.SessionID && name == s.row.Name
}

func TestFileToolsScopeDispatchAndAvailability(t *testing.T) {
	plugintest.Requires(t, "artifact")
	store := &fileMetadataStore{row: attachments.Artifact{ID: "file-1", SessionID: "conversation-files", Name: "report.pdf", Kind: "pdf", Revision: 3}}
	h := newToolHost(store)
	token := grantScope(h, "conversation-files")
	h.SetActiveSession("conversation-files", capsFiles)
	f := &testFileTools{}
	if _, failed := h.runTool("conversation-files", "bad", "send_file", nil); !failed {
		t.Fatal("unauthorized call accepted")
	}
	if _, failed := h.runTool("conversation-files", token, "send_file", nil); !failed {
		t.Fatal("missing service accepted")
	}
	h.SetArtifactFiles(f)
	for name, want := range map[string]string{"send_file": "send", "upload_file_artifact": "import", "send_artifact": "existing"} {
		out, failed := h.runTool("conversation-files", token, name, map[string]any{"path": "output/report.pdf", "artifact_id": "file-1", "revision": 3})
		if failed || f.called != want || f.session != "conversation-files" || !strings.Contains(out, `"revision":3`) {
			t.Fatalf("%s out=%s f=%+v failed=%v", name, out, f, failed)
		}
	}
	for _, args := range []map[string]any{{"artifact_id": "file-1", "revision": -1}, {"artifact_id": "file-1", "revision": 0}, {"artifact_id": "other"}} {
		if _, failed := h.runTool("conversation-files", token, "send_artifact", args); !failed {
			t.Fatal("invalid artifact accepted")
		}
	}
	store.row.SessionID = "another-session"
	if _, failed := h.runTool("conversation-files", token, "send_artifact", map[string]any{"artifact_id": "file-1"}); !failed {
		t.Fatal("cross-session artifact accepted")
	}
	f.err = errors.New("source unavailable")
	if _, failed := h.runTool("conversation-files", token, "send_file", nil); !failed {
		t.Fatal("source error ignored")
	}
	if _, failed := h.runTool("conversation-files", token, "unknown", nil); !failed {
		t.Fatal("unknown tool accepted")
	}
	plain := newToolHost(&memStore{})
	plainToken := grantScope(plain, "plain")
	plain.SetArtifactFiles(f)
	plain.SetActiveSession("plain", capsFiles)
	if _, failed := plain.runTool("plain", plainToken, "send_artifact", nil); !failed {
		t.Fatal("missing metadata accepted")
	}
	if len(fileTools(i18n.ZH)) != 3 {
		t.Fatal("missing file tool schemas")
	}
	store.row.SessionID = "conversation-files"
	h.SetActiveSession("conversation-files", &grantsapi.AgentCapabilities{Tools: []string{"read_artifact"}})
	body, failed := h.runTool("conversation-files", token, "read_artifact", map[string]any{"name": "report.pdf"})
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
	call(t, h, "r", token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write_artifact","arguments":{"name":"report.md","content":"PRIVATE-FILE-BODY"}}}`)
	call(t, h, "r", token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_artifact","arguments":{"name":"report.md"}}}`)
	if audited != 2 {
		t.Fatalf("audit calls: %d", audited)
	}
	args := redactToolArgs("upload_image_artifact", map[string]any{"content": "BASE64-IMAGE", "name": "shot.png"})
	if args["content"] == "BASE64-IMAGE" || args["name"] != "shot.png" {
		t.Fatalf("image trace=%v", args)
	}
}
