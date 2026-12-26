package handlers_test

import (
	"context"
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
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestConversationResourcesUseCurrentOwnedSandbox(t *testing.T) {
	plugintest.Requires(t, "artifact")
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.Open(sessiontest.Stores(hn.db, nil), nil, hn.agents, nil)
	preview := newPreviewFixture(hn.db, nil)
	hn.host.SetPreviewStore(preview)

	if err := hn.agents.Save(agentapi.Agent{Name: "agent", AcpBackend: clicatalog.BackendCursor}); err != nil {
		t.Fatal(err)
	}
	const sessionID = "current"
	token := mcp.NewToken()
	hn.host.SetActiveSession(sessionID, &grants.AgentCapabilities{Tools: []string{grants.ToolPinArtifact, grants.ToolSetPreview, "write_artifact"}})
	sb := sandboxschema.Sandbox{Name: "current-sandbox", ProjectID: "current-project", ProjectOwner: "admin", Token: "guest", Status: "running"}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: sessionID, UserID: "admin", ProjectID: sb.ProjectID, ChatID: "worker", ToolToken: token, AgentName: "agent", SandboxID: sb.ID, Status: sessionstate.Running}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	call := func(tool string, args map[string]any) bool {
		t.Helper()
		req, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
		if err != nil {
			t.Fatal(err)
		}
		status, resp := hn.host.ServeRPC(sessionID, token, req)
		var result struct{ Result *struct{ IsError bool } }
		if err := json.Unmarshal(resp, &result); err != nil {
			t.Fatal(err)
		}
		return status == http.StatusOK && result.Result != nil && !result.Result.IsError
	}
	write := func(name, content, kind string) bool {
		return call("write_artifact", map[string]any{"name": name, "content": content, "kind": kind})
	}
	if !write("demo.html", "<p>demo</p>", "html") {
		t.Fatal("artifact write failed")
	}
	// A local tool call replaces an earlier shared registration.
	if err := preview.ReplacePreview(t.Context(), mcp.PreviewPort{SessionID: sessionID, Port: 8899, Healthy: true}); err != nil {
		t.Fatal(err)
	}
	const activeURL = "https://app.example.com/second"
	_, body := hn.host.ServeRPC(sessionID, token, []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"set_preview","arguments":{"url":"`+activeURL+`"}}}`))
	if active, ok := hn.host.ActivePreview(sessionID); !ok || active.URL != activeURL {
		t.Fatalf("set_preview response: %s", body)
	}
	demo, ok, err := hn.h.Arts.GetRecord(t.Context(), sessionID, "demo.html")
	if err != nil || !ok {
		t.Fatalf("demo: %v, %v", ok, err)
	}
	pin := func(id string, revision int) bool {
		t.Helper()
		args := map[string]any{"artifact_id": id}
		if revision > 0 {
			args["revision"] = revision
		}
		return call(grants.ToolPinArtifact, args)
	}
	hn.host.SetActiveSession(sessionID, &grants.AgentCapabilities{Tools: []string{grants.ToolPinArtifact, "write_artifact"}})
	if call(grants.ToolSetPreview, map[string]any{"url": "https://app.example.com/denied"}) {
		t.Fatal("pinning a file granted access to app registration")
	}
	if !pin(demo.ID, 1) || !pin(demo.ID, 1) {
		t.Fatal("pinning an existing conversation artifact should be idempotent")
	}
	if !write("demo.html", "<p>changed</p>", "html") {
		t.Fatal("updating the pinned file failed")
	}
	if pin(demo.ID, 3) || pin("missing", 0) || pin("demo.html", 0) {
		t.Fatal("pinned a nonexistent ID or revision")
	}
	want := attachments.FileRef{ID: demo.ID, Revision: 1}

	path := "/api/conversations/current/resources"
	var resources struct {
		SessionID       string
		PreviewArtifact *attachments.FileRef
		Artifacts       []artifactschema.Artifact
		Preview         *mcp.PreviewPort
	}
	res := hn.do(http.MethodGet, path, nil)
	if err := json.Unmarshal(res.Body.Bytes(), &resources); err != nil || res.Code != http.StatusOK ||
		resources.SessionID != sessionID || resources.PreviewArtifact == nil || *resources.PreviewArtifact != want ||
		len(resources.Artifacts) != 1 || resources.Artifacts[0].Name != "demo.html" || resources.Artifacts[0].Revision != 2 ||
		resources.Preview == nil || resources.Preview.URL != activeURL {
		t.Fatalf("resources: %d %s (%v)", res.Code, res.Body, err)
	}

	twin := artifactschema.Artifact{ID: "twin", SessionID: sessionID, Name: demo.Name, Kind: "html", Content: "<p>twin</p>", Revision: 1}
	if err := hn.db.Create(&twin).Error; err != nil {
		t.Fatal(err)
	}
	if !pin(twin.ID, 0) {
		t.Fatal("cannot pin a different file with the same name")
	}
	want = attachments.FileRef{ID: twin.ID}
	resources.PreviewArtifact = nil
	res = hn.do(http.MethodGet, path, nil)
	if err := json.Unmarshal(res.Body.Bytes(), &resources); err != nil || resources.PreviewArtifact == nil || *resources.PreviewArtifact != want || len(resources.Artifacts) != 2 {
		t.Fatalf("same-name pin: %s (%v)", res.Body, err)
	}
	if !pin(demo.ID, 1) {
		t.Fatal("cannot pin archived revision")
	}
	want = attachments.FileRef{ID: demo.ID, Revision: 1}
	var deliveries, messages int64
	if err := hn.db.Model(&artifactschema.ArtifactDelivery{}).Count(&deliveries).Error; err != nil || deliveries != 0 {
		t.Fatalf("pin created a delivery: %d %v", deliveries, err)
	}
	if err := hn.db.Model(&conversationschema.ConversationMessage{}).Count(&messages).Error; err != nil || messages != 0 {
		t.Fatalf("pin created a message: %d %v", messages, err)
	}

	// A later registration on another controller must also replace the local URL.
	const remoteURL = "https://app.example.com/third"
	if err := preview.ReplacePreview(t.Context(), mcp.PreviewPort{SessionID: sessionID, URL: remoteURL, Healthy: true}); err != nil {
		t.Fatal(err)
	}
	res = hn.do(http.MethodGet, path, nil)
	resources.Preview = nil
	if err := json.Unmarshal(res.Body.Bytes(), &resources); err != nil || res.Code != http.StatusOK ||
		resources.Preview == nil || resources.Preview.URL != remoteURL || resources.PreviewArtifact == nil || *resources.PreviewArtifact != want {
		t.Fatalf("updated preview: %d %s (%v)", res.Code, res.Body, err)
	}

	next := row
	next.ID, next.ToolToken, next.ChatID = "conversation-next", mcp.NewToken(), "second-worker"
	if err := hn.db.Create(&next).Error; err != nil {
		t.Fatal(err)
	}
	foreign, err := hn.h.Arts.SaveFile(context.Background(), next.ID, "retained.txt", strings.NewReader("retained file"))
	if err != nil {
		t.Fatal(err)
	}
	if pin(foreign.ID, 1) {
		t.Fatal("a shared sandbox granted access to another conversation")
	}
	if err := hn.db.Model(&row).Update("tool_token", mcp.NewToken()).Error; err != nil {
		t.Fatal(err)
	}
	if write("rejected.txt", "revoked", "text") || pin(twin.ID, 0) {
		t.Fatal("the replaced session token still authorized")
	}
	var current conversationschema.Conversation
	if err := hn.db.Take(&current, "id = ?", sessionID).Error; err != nil || current.PreviewArtifact == nil || *current.PreviewArtifact != want {
		t.Fatalf("failed pin changed the selection: %+v (%v)", current.PreviewArtifact, err)
	}
	res = hn.do(http.MethodGet, "/api/conversations/conversation-next/resources", nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"previewArtifact":null`) || !strings.Contains(res.Body.String(), "conversation-next") || strings.Contains(res.Body.String(), "demo.html") || strings.Contains(res.Body.String(), remoteURL) || !strings.Contains(res.Body.String(), "retained.txt") {
		t.Fatalf("other conversation in shared sandbox: %d %s", res.Code, res.Body)
	}

	if err := hn.db.Model(&row).Update("user_id", "other-user").Error; err != nil {
		t.Fatal(err)
	}
	if res := hn.do(http.MethodGet, path, nil); res.Code != http.StatusNotFound {
		t.Fatalf("another user's resources: %d %s", res.Code, res.Body)
	}
}
