package handlers_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/http/handlers"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/mcp/toolregtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/filestore"
)

type fileProject struct {
	turn attachments.Turn
	body []byte
}

func (p *fileProject) CurrentConversationTurn(context.Context, string) (attachments.Turn, error) {
	return p.turn, nil
}
func (*fileProject) NotifySession(string)                {}
func (*fileProject) ArtifactChanged(string, string, int) {}
func (*fileProject) ArtifactWriteScope(context.Context, string, string) (attachments.Turn, error) {
	return attachments.Turn{}, context.Canceled
}

func TestArtifactFileMCPDeliveryAndHTTPRange(t *testing.T) {
	plugintest.Requires(t, "artifact")
	files := &fileProject{body: []byte("%PDF-1.7\noriginal report bytes\n")}
	var inputs plugintest.NodeInputs
	inputs.UseProject(files)
	h := newHarnessWithInputs(t, inputs)
	caps := &grants.AgentCapabilities{Tools: []string{"send_artifact", "register_artifact"}}
	if err := h.agents.Save(agentapi.Agent{Name: "files", AcpBackend: clicatalog.BackendCursor, Capabilities: caps}); err != nil {
		t.Fatal(err)
	}
	project := "deliveries"
	sb := sandboxschema.Sandbox{Name: "delivery-sandbox", ProjectID: project, ProjectOwner: "admin", Status: sandboxstate.SandboxStatusRunning}
	seedArtifactContractRows(t, h, &sb)
	token := "fixture-chat-files"
	seedArtifactContractRows(t, h, &conversationschema.Conversation{ID: "conversation-files", UserID: "admin", AgentName: "files", ChatID: "chat-files",
		ProjectID: project, SpaceID: "root", Status: sessionstate.Running, SandboxID: sb.ID})
	files.turn = attachments.Turn{SessionID: "conversation-files", TurnID: "user-1", SandboxID: sb.ID}
	h.host.SetActiveSession("conversation-files", caps)
	imported, failure, status := h.registerFile(t, "conversation-files", token, "报告.pdf", files.body)
	if status != http.StatusOK || failure != "" || imported.Revision != 1 || imported.ArtifactID == "" || imported.Caption != "" {
		t.Fatalf("upload=%+v error=%q status=%d", imported, failure, status)
	}
	var count int64
	if err := h.db.Model(&conversationschema.ConversationMessage{}).Where("turn_id = ?", files.turn.TurnID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("upload alone created a reply: %d, %v", count, err)
	}
	args := map[string]any{"artifact_id": imported.ArtifactID, "revision": 1, "operation_id": "send-first", "caption": "报告"}
	file, failure, status := h.callFileTool(t, "send_artifact", args, token)
	if status != 200 || failure != "" || file.ArtifactID != imported.ArtifactID || file.Kind != "pdf" || file.Revision != 1 {
		t.Fatalf("send=%+v error=%v status=%d", file, failure, status)
	}
	if _, _, status = h.callFileTool(t, "send_artifact", args, "wrong"); status != http.StatusUnauthorized {
		t.Fatalf("wrong credential status=%d", status)
	}
	duplicate, failure, status := h.callFileTool(t, "send_artifact", args, token)
	if status != http.StatusOK || failure != "" || duplicate != file {
		t.Fatalf("duplicate=%+v error=%v", duplicate, failure)
	}
	requireArtifactRanges(t, h, file, files.body)
	first := append([]byte(nil), files.body...)
	files.body = []byte("%PDF-1.7\nupdated report bytes\n")
	updated, failure, status := h.uploadFile(t, "conversation-files", token, "报告.pdf", files.body, "send_artifact")
	if status != http.StatusOK || failure != "" || updated.ArtifactID != file.ArtifactID || updated.Revision != 2 {
		t.Fatalf("updated=%+v error=%v", updated, failure)
	}
	w := h.do("GET", "/api/artifacts/"+file.ArtifactID+"/download?revision=1", nil)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), first) {
		t.Fatalf("historical download=%d %q", w.Code, w.Body.Bytes())
	}
	if !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("disposition=%s", w.Header().Get("Content-Disposition"))
	}
	if _, failure, status = h.callFileTool(t, "send_artifact", map[string]any{"artifact_id": "missing", "revision": 1, "operation_id": "unknown"}, token); status != http.StatusOK || failure != "artifact not found or not readable in current scope" {
		t.Fatalf("unknown artifact: %d %q", status, failure)
	}
	if _, failure, status = h.callFileTool(t, "send_artifact", map[string]any{"path": "missing.pdf", "operation_id": "path"}, token); status != http.StatusOK || failure == "" {
		t.Fatalf("public path send: %d %q", status, failure)
	}
	if replay, failure, status := h.callFileTool(t, "send_artifact", args, token); status != http.StatusOK || failure != "" || replay != file {
		t.Fatalf("replay: %+v %d %q", replay, status, failure)
	}
	var reply conversationschema.ConversationMessage
	if err := h.db.First(&reply, "id = ?", "reply:user-1").Error; err != nil || len(reply.Files) != 2 || reply.Files[0] != file || reply.Files[1] != updated {
		t.Fatalf("reply=%+v err=%v", reply, err)
	}
}

func (h *harness) callFileTool(t *testing.T, tool string, args map[string]any, credential string) (attachments.ArtifactAttachment, string, int) {
	t.Helper()
	request, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/mcp/sessions/conversation-files", bytes.NewReader(request))
	r.Header.Set("Authorization", "Bearer "+credential)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.r.ServeHTTP(w, r)
	return fileResult(t, w)
}

func (h *harness) registerFile(t *testing.T, session, token, name string, data []byte) (attachments.ArtifactAttachment, string, int) {
	t.Helper()
	return h.uploadFile(t, session, token, name, data, "register_artifact")
}

func (h *harness) uploadFile(t *testing.T, session, token, name string, data []byte, tool string) (attachments.ArtifactAttachment, string, int) {
	t.Helper()
	host := mcp.NewTransport()
	defer host.Stop()
	tools := host.ToolInputs()
	toolregtest.SetArtifacts(&tools, h.artifacts, h.features.Artifacts.Delivery)
	if err := host.InstallTools(tools); err != nil {
		t.Fatal(err)
	}
	if err := host.BindPlatform(func(ctx context.Context, id, bearer string) (context.Context, *grants.AgentCapabilities, error) {
		if !h.host.AuthorizeSession(id, bearer) {
			return ctx, nil, mcp.ErrUnauthorized
		}
		return ctx, h.host.ActiveCaps(id), nil
	}); err != nil {
		t.Fatal(err)
	}
	r := mcptest.UploadRequest(t, session, token, tool, name, fmt.Sprintf("%x", sha256.Sum256(data)), data)
	w := httptest.NewRecorder()
	h.routes.Runner(&handlers.Handlers{MCP: host}).ServeHTTP(w, r)
	return fileResult(t, w)
}

func fileResult(t *testing.T, w *httptest.ResponseRecorder) (attachments.ArtifactAttachment, string, int) {
	t.Helper()
	var response struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if w.Code != 200 {
		return attachments.ArtifactAttachment{}, w.Body.String(), w.Code
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Result.Content) != 1 {
		t.Fatalf("response=%s", w.Body.String())
	}
	if response.Result.IsError {
		return attachments.ArtifactAttachment{}, response.Result.Content[0].Text, w.Code
	}
	var attachment attachments.ArtifactAttachment
	if err := json.Unmarshal([]byte(response.Result.Content[0].Text), &attachment); err != nil {
		t.Fatal(err)
	}
	return attachment, "", w.Code
}

func requireArtifactRanges(t *testing.T, h *harness, file attachments.ArtifactAttachment, body []byte) {
	t.Helper()
	var raw string
	if err := h.db.Table("artifacts").Select("content").Where("id = ?", file.ArtifactID).Row().Scan(&raw); err != nil || !filestore.IsRef(raw) {
		t.Fatalf("stored=%q err=%v", raw, err)
	}
	request := httptest.NewRequest("GET", "/api/artifacts/"+file.ArtifactID+"/raw?revision=1", nil)
	request.Header = h.wsHeader()
	request.Header.Set("Range", "bytes=0-7")
	w := httptest.NewRecorder()
	h.r.ServeHTTP(w, request)
	if w.Code != http.StatusPartialContent || !bytes.Equal(w.Body.Bytes(), body[:8]) || !strings.HasPrefix(w.Header().Get("Content-Range"), "bytes 0-7/") {
		t.Fatalf("range status=%d body=%q headers=%v", w.Code, w.Body.Bytes(), w.Header())
	}
	if w.Header().Get("ETag") == "" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers=%v", w.Header())
	}
	w = h.do("HEAD", "/api/artifacts/"+file.ArtifactID+"/raw?revision=1", nil)
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Length") == "" {
		t.Fatalf("HEAD=%d %s", w.Code, w.Body.String())
	}
}

func (*fileProject) RequireTool(context.Context, string, string, string) error { return nil }
