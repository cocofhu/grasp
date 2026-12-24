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
	"github.com/cocofhu/grasp/plugins/artifact"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

func TestConversationResourcesUseCurrentOwnedSandbox(t *testing.T) {
	plugintest.Requires(t, "artifact")
	hn := newHarness(t)
	hn.h.Conversation = sessionapp.Open(sessiontest.Stores(hn.db, nil), nil, hn.h.Agents, nil)
	preview := newPreviewFixture(hn.db, nil)
	hn.host.SetPreviewStore(preview)
	hn.host.SetArtifactPreviewHook(artifact.BindWorkspace(preview.ActiveWorkspace).PinConversationArtifact)

	if err := hn.h.Agents.Save(agentapi.Agent{Name: "agent", AcpBackend: clicatalog.BackendCursor}); err != nil {
		t.Fatal(err)
	}
	const sessionID = "current"
	token := mcp.NewToken()
	hn.host.SetActiveSession(sessionID, &grants.AgentCapabilities{Tools: []string{grants.ToolSetArtifactPreview, grants.ToolSetPreview, "write_artifact"}})
	sb := sandboxschema.Sandbox{Name: "current-sandbox", ProjectID: "current-project", ProjectOwner: "admin", Token: "guest", Status: "running"}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: sessionID, UserID: "admin", ProjectID: sb.ProjectID, ChatID: "worker", ToolToken: token, AgentName: "agent", SandboxID: sb.ID, Status: sessionstate.Running}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	write := func(name, content, kind string) bool {
		req, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "write_artifact", "arguments": map[string]any{"name": name, "content": content, "kind": kind}}})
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
	pin := func() bool {
		t.Helper()
		_, body := hn.host.ServeRPC(sessionID, token, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_artifact_preview","arguments":{"name":"demo.html"}}}`))
		var response struct {
			Result *struct {
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.Unmarshal(body, &response); err != nil || response.Result == nil {
			t.Fatalf("pin response: %s (%v)", body, err)
		}
		return !response.Result.IsError
	}
	if !pin() || !pin() {
		t.Fatal("pinning an existing Conversation artifact should be idempotent")
	}

	path := "/api/conversations/current/resources"
	var resources struct {
		SessionID       string
		PreviewArtifact string
		Artifacts       []artifactschema.Artifact
		Preview         *mcp.PreviewPort
	}
	res := hn.do(http.MethodGet, path, nil)
	if err := json.Unmarshal(res.Body.Bytes(), &resources); err != nil || res.Code != http.StatusOK ||
		resources.SessionID != sessionID || resources.PreviewArtifact != "demo.html" ||
		len(resources.Artifacts) != 1 || resources.Artifacts[0].Name != "demo.html" ||
		resources.Preview == nil || resources.Preview.URL != activeURL {
		t.Fatalf("resources: %d %s (%v)", res.Code, res.Body, err)
	}

	// A later registration on another controller must also replace the local URL.
	const remoteURL = "https://app.example.com/third"
	if err := preview.ReplacePreview(t.Context(), mcp.PreviewPort{SessionID: sessionID, URL: remoteURL, Healthy: true}); err != nil {
		t.Fatal(err)
	}
	res = hn.do(http.MethodGet, path, nil)
	resources.Preview = nil
	if err := json.Unmarshal(res.Body.Bytes(), &resources); err != nil || res.Code != http.StatusOK ||
		resources.Preview == nil || resources.Preview.URL != remoteURL || resources.PreviewArtifact != "demo.html" {
		t.Fatalf("updated preview: %d %s (%v)", res.Code, res.Body, err)
	}

	next := row
	next.ID, next.ToolToken, next.ChatID = "conversation-next", mcp.NewToken(), "second-worker"
	if err := hn.db.Create(&next).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Model(&row).Update("tool_token", mcp.NewToken()).Error; err != nil {
		t.Fatal(err)
	}
	if write("rejected.txt", "revoked", "text") {
		t.Fatal("the replaced session token still authorized")
	}
	if _, err := hn.h.Arts.SaveFile(context.Background(), next.ID, "retained.txt", strings.NewReader("retained file")); err != nil {
		t.Fatal(err)
	}
	res = hn.do(http.MethodGet, "/api/conversations/conversation-next/resources", nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "conversation-next") || strings.Contains(res.Body.String(), "demo.html") || strings.Contains(res.Body.String(), remoteURL) || !strings.Contains(res.Body.String(), "retained.txt") {
		t.Fatalf("other conversation in shared sandbox: %d %s", res.Code, res.Body)
	}

	if err := hn.db.Model(&row).Update("user_id", "other-user").Error; err != nil {
		t.Fatal(err)
	}
	if res := hn.do(http.MethodGet, path, nil); res.Code != http.StatusNotFound {
		t.Fatalf("another user's resources: %d %s", res.Code, res.Body)
	}
}
