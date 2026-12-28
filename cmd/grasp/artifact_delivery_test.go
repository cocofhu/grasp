package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/accounts/authtest"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
)

// Exercise the generated tool inputs with a real queue claim and no preview.
func openCompiledToolTurn(t *testing.T, tools ...string) (*installationServices, conversationschema.Conversation, turnqueue.PendingTurn) {
	t.Helper()
	cfg, services := openCompiledServices(t)
	core, err := startInstallationServices(t.Context(), cfg, services)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.close(context.WithoutCancel(t.Context())); err != nil {
			t.Error(err)
		}
	})
	residents := core.Sandbox.OpenResidents(nil, "compiled")
	workspaces := core.Projects.Service.Open(residents.AcquireProject)
	t.Cleanup(workspaces.Stop)
	sessions, err := core.AgentLoop.Project.Open(workspaces, residents)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sessions.StopQueueEdits)

	db := core.Storage.DB
	authtest.SeedAccount(t, db, "alice", "fixture", false)
	agent := agentapi.Agent{Name: "files", AcpBackend: clicatalog.BackendCursor,
		Capabilities: &grants.AgentCapabilities{Tools: tools}}
	if err := core.Agent.Catalog.Save(agent); err != nil {
		t.Fatal(err)
	}
	sb := sandboxschema.Sandbox{Name: "guest", ProjectID: "project", ProjectOwner: "alice", Status: sandboxstate.SandboxStatusRunning}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	chat := conversationschema.Conversation{
		ID: "session", UserID: sb.ProjectOwner, ProjectID: sb.ProjectID, SandboxID: sb.ID, AgentName: agent.Name,
		Status: sessionstate.Running, ChatID: "chat",
	}
	if err := db.Create(&chat).Error; err != nil {
		t.Fatal(err)
	}
	turn := turnqueue.PendingTurn{ID: "request", Started: true, Payload: []byte(`{"ID":"request","Claim":"owner"}`)}
	if err := core.Conversation.Queues.Save(chat.ID, []turnqueue.PendingTurn{turn}); err != nil {
		t.Fatal(err)
	}
	return core, chat, turn
}

func TestCompiledArtifactDeliveryBeforePreview(t *testing.T) {
	plugintest.Requires(t, "artifact")
	core, chat, turn := openCompiledToolTurn(t, "get_history", "register_artifact", "send_artifact")
	db := core.Storage.DB
	call := func(name string, args map[string]any, wantError bool) string {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		if err != nil {
			t.Fatal(err)
		}
		status, response := core.Mcp.Host.ServeRPC(chat.ID, mcptest.Grant(core.Mcp.Host, chat.ID), raw)
		var rpc struct {
			Result struct {
				Content []struct{ Text string }
				IsError bool
			}
		}
		if status != http.StatusOK || json.Unmarshal(response, &rpc) != nil || len(rpc.Result.Content) != 1 || rpc.Result.IsError != wantError {
			t.Fatalf("%s: HTTP %d %s", name, status, response)
		}
		return rpc.Result.Content[0].Text
	}
	var page struct{ ConversationID string }
	if got := call("get_history", map[string]any{"view": "messages"}, false); json.Unmarshal([]byte(got), &page) != nil || page.ConversationID != chat.ID {
		t.Fatalf("history before delivery: %s", got)
	}
	// A regular RPC cannot register a path. Seed a file for the delivery test.
	call("register_artifact", map[string]any{"path": "report.txt", "operation_id": "before-preview"}, true)
	if _, err := core.Http.Handlers.SessionArtifacts.(attachments.Service).SaveFile(attachments.WithTurn(t.Context(), turn.ID), chat.ID, "report.txt", strings.NewReader("ready")); err != nil {
		t.Fatal(err)
	}
	file, ok, err := core.Http.Handlers.SessionArtifacts.(attachments.Service).GetRecord(t.Context(), chat.ID, "report.txt")
	if err != nil || !ok || file.Revision != 1 {
		t.Fatalf("saved file: %+v, %v", file, err)
	}
	send := map[string]any{"artifact_id": file.ID, "revision": 1, "operation_id": "send", "caption": "original"}
	first := call("send_artifact", send, false)
	send["caption"] = "retry"
	var delivered attachments.ArtifactAttachment
	if got := call("send_artifact", send, false); got != first || json.Unmarshal([]byte(got), &delivered) != nil ||
		delivered.ArtifactID != file.ID || delivered.Revision != 1 || delivered.Caption != "original" {
		t.Fatalf("retry returned %s, original %s", got, first)
	}
	if err := core.Conversation.Queues.Save(chat.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := call("send_artifact", send, true); got != "send_artifact failed: there is no active Conversation turn" {
		t.Fatalf("send after turn ended: %q", got)
	}
	if _, err := core.AgentLoop.Project.CurrentConversationTurn(t.Context(), chat.ID); err == nil || err.Error() != "there is no active Conversation turn" {
		t.Fatalf("register after turn ended: %v", err)
	}
	var reply conversationschema.ConversationMessage
	if err := db.First(&reply, "id = ?", "reply:"+turn.ID).Error; err != nil || len(reply.Files) != 1 || reply.Files[0] != delivered {
		t.Fatalf("reply: %+v, %v", reply, err)
	}
}
