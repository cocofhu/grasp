package handlers_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/session/sessiontest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/preview"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestConversationResourcesUseCurrentOwnedSandbox(t *testing.T) {
	plugintest.Requires(t, "artifact")
	f := newConversationResourcesFixture(t)
	if !f.write(t, "demo.html", "<p>demo</p>", "html") {
		t.Fatal("artifact write failed")
	}
	const activeURL = "https://app.example.com/second"
	f.registerApp(t, activeURL)

	demo, ok, err := f.artifacts.GetRecord(t.Context(), f.session.ID, "demo.html")
	if err != nil || !ok {
		t.Fatalf("demo: %v, %v", ok, err)
	}
	if !f.pin(t, demo.ID, 1) || !f.pin(t, demo.ID, 1) {
		t.Fatal("pinning an existing conversation artifact should be idempotent")
	}
	if !f.write(t, "demo.html", "<p>changed</p>", "html") {
		t.Fatal("updating the pinned file failed")
	}
	if f.pin(t, demo.ID, 3) || f.pin(t, "missing", 0) || f.pin(t, "demo.html", 0) {
		t.Fatal("pinned a nonexistent ID or revision")
	}
	pinned := attachments.FileRef{ID: demo.ID, Revision: 1}
	files := f.assertResources(t, pinned, activeURL)
	if len(files) != 1 || files[0].ID != demo.ID || files[0].Name != "demo.html" || files[0].Revision != 2 {
		t.Fatalf("live artifact after update: %+v", files)
	}

	twin := artifactschema.Artifact{ID: "twin", SessionID: f.session.ID, Name: demo.Name, Kind: "html", Content: "<p>twin</p>", Revision: 1}
	if err := f.db.Create(&twin).Error; err != nil {
		t.Fatal(err)
	}
	if !f.pin(t, twin.ID, 0) {
		t.Fatal("cannot pin a different file with the same name")
	}
	if files := f.assertResources(t, attachments.FileRef{ID: twin.ID}, activeURL); len(files) != 2 {
		t.Fatalf("same-name artifacts: %+v", files)
	}
	if !f.pin(t, demo.ID, 1) {
		t.Fatal("cannot pin archived revision")
	}
	f.assertNoDeliveriesOrMessages(t)

	// A later registration on another controller must also replace the local URL.
	const remoteURL = "https://app.example.com/third"
	if err := f.preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{SessionID: f.session.ID, URL: remoteURL, Healthy: true}); err != nil {
		t.Fatal(err)
	}
	f.assertResources(t, pinned, remoteURL)
	f.assertSessionIsolation(t, remoteURL, pinned, twin.ID)
}

type conversationResourcesFixture struct {
	*harness
	session conversationschema.Conversation
	preview *preview.Service
}

func newConversationResourcesFixture(t *testing.T) *conversationResourcesFixture {
	t.Helper()
	files := &fileProject{}
	var inputs plugintest.NodeInputs
	inputs.UseProject(files)
	hn := newHarnessWithInputs(t, inputs)
	hn.h.Conversation = sessionapp.Open(sessiontest.Stores(hn.db, nil), nil, hn.agents, nil)
	preview := newPreviewFixture(hn.db, hn.mgr)
	hn.h.Preview = preview
	if err := hn.agents.Save(agentapi.Agent{Name: "agent", AcpBackend: clicatalog.BackendCursor}); err != nil {
		t.Fatal(err)
	}
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("current-sandbox"), ProjectID: "current-project", ProjectOwner: "admin", Token: "guest", Status: "running"}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{
		ID: "current", UserID: "admin", ProjectID: sb.ProjectID, ChatID: "worker", ToolToken: mcp.NewToken(),
		AgentName: "agent", SandboxID: sb.ID, Status: sessionstate.Running,
	}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	files.turn = attachments.Turn{SessionID: row.ID, TurnID: "request", SandboxID: sb.ID}
	hn.host.SetActiveSession(row.ID, &grants.AgentCapabilities{Tools: []string{grants.ToolPinArtifact, grants.ToolSetPreview, "write_artifact"}})
	return &conversationResourcesFixture{harness: hn, session: row, preview: preview}
}

func (f *conversationResourcesFixture) call(t *testing.T, tool string, args map[string]any) bool {
	t.Helper()
	req, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, resp := f.host.ServeRPC(f.session.ID, f.session.ToolToken, req)
	var result struct{ Result *struct{ IsError bool } }
	if err := json.Unmarshal(resp, &result); err != nil {
		t.Fatal(err)
	}
	return status == http.StatusOK && result.Result != nil && !result.Result.IsError
}

func (f *conversationResourcesFixture) write(t *testing.T, name, content, kind string) bool {
	t.Helper()
	return f.call(t, "write_artifact", map[string]any{"name": name, "content": content, "kind": kind})
}

func (f *conversationResourcesFixture) pin(t *testing.T, id string, revision int) bool {
	t.Helper()
	args := map[string]any{"artifact_id": id}
	if revision > 0 {
		args["revision"] = revision
	}
	return f.call(t, grants.ToolPinArtifact, args)
}

func (f *conversationResourcesFixture) registerApp(t *testing.T, url string) {
	t.Helper()
	// A local tool call replaces an earlier shared registration.
	if err := f.preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{SessionID: f.session.ID, Port: 8899, Healthy: true}); err != nil {
		t.Fatal(err)
	}
	if !f.call(t, grants.ToolSetPreview, map[string]any{"url": url}) {
		t.Fatal("set_preview failed")
	}
	if active, err := f.preview.ActivePreview(f.session.ID); err != nil || active == nil || active.URL != url {
		t.Fatalf("active preview: %+v, want %s", active, url)
	}
	f.host.SetActiveSession(f.session.ID, &grants.AgentCapabilities{Tools: []string{grants.ToolPinArtifact, "write_artifact"}})
	if f.call(t, grants.ToolSetPreview, map[string]any{"url": "https://app.example.com/denied"}) {
		t.Fatal("pinning a file granted access to app registration")
	}
}

func (f *conversationResourcesFixture) assertResources(t *testing.T, want attachments.FileRef, appURL string) []artifactschema.Artifact {
	t.Helper()
	var resources struct {
		SessionID       string
		PreviewArtifact *attachments.FileRef
		Artifacts       []artifactschema.Artifact
		Preview         *previewtypes.PreviewPort
	}
	res := f.do(http.MethodGet, "/api/conversations/"+f.session.ID+"/resources", nil)
	if err := json.Unmarshal(res.Body.Bytes(), &resources); err != nil || res.Code != http.StatusOK || resources.SessionID != f.session.ID {
		t.Fatalf("resources: %d %s (%v)", res.Code, res.Body, err)
	}
	if got := resources.PreviewArtifact; got == nil || *got != want {
		t.Fatalf("pinned artifact: %+v, want %+v", got, want)
	}
	if got := resources.Preview; got == nil || got.URL != appURL {
		t.Fatalf("app preview: %+v, want %s", got, appURL)
	}
	return resources.Artifacts
}

func (f *conversationResourcesFixture) assertNoDeliveriesOrMessages(t *testing.T) {
	t.Helper()
	var deliveries, messages int64
	if err := f.db.Model(&artifactschema.ArtifactDelivery{}).Count(&deliveries).Error; err != nil || deliveries != 0 {
		t.Fatalf("pin created a delivery: %d %v", deliveries, err)
	}
	if err := f.db.Model(&conversationschema.ConversationMessage{}).Count(&messages).Error; err != nil || messages != 0 {
		t.Fatalf("pin created a message: %d %v", messages, err)
	}
}

func (f *conversationResourcesFixture) assertSessionIsolation(t *testing.T, appURL string, pinned attachments.FileRef, twinID string) {
	t.Helper()
	next := f.session
	next.ID, next.ToolToken, next.ChatID = "conversation-next", mcp.NewToken(), "second-worker"
	if err := f.db.Create(&next).Error; err != nil {
		t.Fatal(err)
	}
	foreign, err := f.artifacts.SaveFile(t.Context(), next.ID, "retained.txt", strings.NewReader("retained file"))
	if err != nil {
		t.Fatal(err)
	}
	if f.pin(t, foreign.ID, 1) {
		t.Fatal("a shared sandbox granted access to another conversation")
	}
	f.assertRevokedToken(t, pinned, twinID)

	res := f.do(http.MethodGet, "/api/conversations/"+next.ID+"/resources", nil)
	body := res.Body.String()
	if res.Code != http.StatusOK || !strings.Contains(body, `"previewArtifact":null`) || !strings.Contains(body, next.ID) ||
		strings.Contains(body, "demo.html") || strings.Contains(body, appURL) || !strings.Contains(body, "retained.txt") {
		t.Fatalf("other conversation in shared sandbox: %d %s", res.Code, body)
	}

	if err := f.db.Model(&f.session).Update("user_id", "other-user").Error; err != nil {
		t.Fatal(err)
	}
	if res := f.do(http.MethodGet, "/api/conversations/"+f.session.ID+"/resources", nil); res.Code != http.StatusNotFound {
		t.Fatalf("another user's resources: %d %s", res.Code, res.Body)
	}
}

func (f *conversationResourcesFixture) assertRevokedToken(t *testing.T, pinned attachments.FileRef, twinID string) {
	t.Helper()
	// Keep the original token on the caller while replacing it in storage.
	row := f.session
	if err := f.db.Model(&row).Update("tool_token", mcp.NewToken()).Error; err != nil {
		t.Fatal(err)
	}
	if f.write(t, "rejected.txt", "revoked", "text") || f.pin(t, twinID, 0) {
		t.Fatal("the replaced session token still authorized")
	}
	var current conversationschema.Conversation
	if err := f.db.Take(&current, "id = ?", f.session.ID).Error; err != nil || current.PreviewArtifact == nil || *current.PreviewArtifact != pinned {
		t.Fatalf("failed pin changed the selection: %+v (%v)", current.PreviewArtifact, err)
	}
}
