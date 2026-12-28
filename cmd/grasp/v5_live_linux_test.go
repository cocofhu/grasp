package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/cocofhu/grasp/cmd/grasp/config"
	"github.com/cocofhu/grasp/internal/plugintest"
	sessionapp "github.com/cocofhu/grasp/plugins/agent-loop/execution/session"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/projects/repositories/api/reporef"
	"github.com/cocofhu/grasp/plugins/projects/workspaces/api/worktree"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// One process per installation, as in TestPlatformTurnServers. The script
// owns both databases, listeners and bucket. No bearer leaves this process
// except in an Authorization header to one of its two test listeners.
type entryProbe struct {
	Config, Identity, Source, Sibling, Marker string
	OtherSource, OtherSibling, OtherRunner    string
	Seed                                      bool
}

func TestLiveEntryIsolation(t *testing.T) {
	if os.Getenv("GRASP_V5_PROBE") != "1" {
		t.Skip("requires scripts/v5-smoke.py --case entries")
	}
	var in entryProbe
	if json.NewDecoder(os.Stdin).Decode(&in) != nil || in.Identity == "" || in.Source == in.OtherSource ||
		in.Sibling == in.OtherSibling || len(in.Marker) != 64 || config.Load(in.Config) != nil {
		t.Fatal("invalid V5 fixture")
	}
	cfg := config.GetConfig()
	for _, raw := range []string{cfg.Database.DSN, cfg.Server.MCPAdvertise, in.OtherRunner, cfg.Storage.S3.Endpoint, os.Getenv("GRASP_REDIS_URL")} {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() != "127.0.0.1" {
			t.Fatal("expected private loopback fixture")
		}
	}
	cfg.Database.TenantID = in.Identity
	t.Setenv("GRASP_SECRETS_KEY", cfg.SecretsKey())
	core := openPreviewInstallation(t, cfg)
	client, err := gateway.NewConfiguredGatewayClient(cfg.Sandbox)
	if err != nil {
		t.Fatal("open V5 pool")
	}
	t.Cleanup(func() { closePreviewTestResource(t, client) })
	// Use the compiled side chat fixture for the destination CLI. The grant
	// verifier still inspects the actual resident on the configured pool.
	chat := sandboxtest.NewRestoreChat(false)
	residents := &handoffResident{Service: core.Sandbox.OpenResidents(client, in.Identity), chat: chat}
	ws := core.Projects.Service.Open(func(context.Context, string, string, []reporef.SessionRepo) (worktree.Client, func(), error) {
		return emptyCheckout{}, func() {}, nil
	})
	t.Cleanup(ws.Stop)
	sessions, err := core.AgentLoop.Project.Open(ws, residents)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sessions.StopQueueEdits)
	source, err := sessions.Require(in.Source, "v5-admin")
	if err != nil || source.AgentName != "Assistant" {
		t.Fatal("wrong V5 source")
	}
	tools := []string{grants.ToolListSessions, grants.ToolCreateSession, grants.ToolSendMessage, grants.ToolGetMessages, "get_artifact"}
	store := core.Http.Handlers.SessionArtifacts.(attachments.Service)
	if in.Seed {
		agent, ok := core.Agent.Catalog.Get(source.AgentName)
		if !ok {
			t.Fatal("missing source agent")
		}
		agent.Capabilities = &grants.AgentCapabilities{Tools: tools}
		if err := core.Agent.Catalog.Save(agent); err != nil {
			t.Fatal(err)
		}
		if _, err := store.SaveFile(t.Context(), in.Source, "twin.txt", strings.NewReader(in.Marker)); err != nil {
			t.Fatal(err)
		}
	}
	in.checkDelta(t)
	lookup := sessionapp.BindingLookup{ChatBinding: core.Conversation.ExecutionRecords.Active.ChatBinding,
		Residents: core.Sandbox.ExecutionResidents, Agents: core.Agent.Catalog, CheckMembership: core.Identity.CheckMembership}
	token := in.grant(t, core.Conversation.Queues.Fenced(), lookup.PlatformAccess(core.Storage.DB, client), tools)
	local := &nodeProcess{url: cfg.Server.MCPAdvertise}
	read := in.checkArtifact(t, store, local, token)
	target := in.createSide(t, core, sessions, chat, token)
	in.checkSideMessages(t, core, sessions, chat, local, token, target)
	in.verifyAccess(t, local, token, target, read)
	fmt.Println("V5 target", target)
}

// Return the exact RPC that succeeded locally so every denial exercises
// the same artifact ID and numeric revision, including after a pool switch.
func (in entryProbe) checkArtifact(t *testing.T, store attachments.Service, local *nodeProcess, token string) string {
	t.Helper()
	const name = "twin.txt"
	file, found, err := store.GetRecord(t.Context(), in.Source, name)
	if err != nil || !found || file.ID == "" || file.SessionID != in.Source || file.Revision != 1 {
		t.Fatal("missing local V5 artifact revision")
	}
	read := entryCall("get_artifact", map[string]any{"artifact_id": file.ID, "revision": file.Revision})
	body := local.request(t, "POST", "/mcp/sessions/"+in.Source, token, read, 200)
	var meta struct {
		ArtifactID, Name, SHA256 string
		Revision, SizeBytes      int
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(in.Marker)))
	if json.Unmarshal([]byte(entryResult(t, body, false)), &meta) != nil ||
		meta.ArtifactID != file.ID || meta.Revision != 1 || meta.Name != name ||
		meta.SizeBytes != len(in.Marker) || meta.SHA256 != digest {
		t.Fatal("wrong V5 artifact manifest from Runner MCP")
	}
	return read
}

func (in entryProbe) createSide(t *testing.T, core *installationServices, sessions *sessionapp.Service, chat *sandboxtest.RestoreChat, token string) string {
	t.Helper()
	body := []byte(sideCreation())
	status, response := core.Mcp.Host.ServeRPC(in.OtherSource, token, body)
	if status == 200 {
		entryResult(t, string(response), true)
	} else if status != 401 {
		t.Fatalf("foreign creation HTTP %d", status)
	}
	status, data := core.Mcp.Host.ServeRPC(in.Source, token, body)
	var receipt workspaceReceipt
	if status != 200 || json.Unmarshal([]byte(entryResult(t, string(data), false)), &receipt) != nil || receipt.SessionID == "" {
		t.Fatal("missing side chat receipt")
	}
	source, err := sessions.Require(in.Source, "v5-admin")
	if err != nil {
		t.Fatal(err)
	}
	target, err := sessions.Require(receipt.SessionID, source.UserID)
	if err != nil || target.ProjectID != source.ProjectID || target.SpaceID != source.SpaceID || target.SourceSessionID != in.Source || len(chat.Seen()) != 0 {
		t.Fatal("wrong workspace or creation sent a message")
	}
	return target.ID
}

func sideCreation() string {
	return entryCall(grants.ToolCreateSession, map[string]any{"requestId": "v5", "agentName": "Assistant"})
}

func sideMessageCall(id, prompt, request string) string {
	return entryCall(grants.ToolSendMessage, map[string]any{
		"sessionId": id, "message": prompt, "requestId": request,
	})
}

func (in entryProbe) checkSideMessages(t *testing.T, core *installationServices, sessions *sessionapp.Service, chat *sandboxtest.RestoreChat, local *nodeProcess, token, target string) {
	t.Helper()
	route := "/mcp/sessions/" + in.Source
	for _, dest := range []struct{ id, key string }{{target, "v5-first"}, {in.Sibling, "v5-existing"}} {
		body := sideMessageCall(dest.id, in.Marker, dest.key)
		status, data := core.Mcp.Host.ServeRPC(in.Source, token, []byte(body))
		var receipt workspaceReceipt
		first := entryResult(t, string(data), false)
		if status != 200 || json.Unmarshal([]byte(first), &receipt) != nil || receipt.SessionID != dest.id || receipt.MessageID == "" || receipt.Status != "queued" {
			t.Fatal("wrong queued message receipt")
		}
		sandboxtest.WaitFor(t, "controlled delivery", func() bool { return sessions.ActiveCount() == 0 })
		if entryResult(t, local.request(t, "POST", route, token, body, 200), false) != first {
			t.Fatal("replay changed the receipt")
		}
		read := entryCall(grants.ToolGetMessages, map[string]any{"sessionId": dest.id})
		result := entryResult(t, local.request(t, "POST", route, token, read, 200), false)
		var page struct {
			Messages []struct{ ID, Content string }
		}
		if json.Unmarshal([]byte(result), &page) != nil || len(page.Messages) == 0 || page.Messages[0].ID != receipt.MessageID || page.Messages[0].Content != in.Marker {
			t.Fatal("polling returned the wrong side chat input")
		}
	}
	if in.Seed && !slices.Equal(chat.Seen(), []string{in.Marker, in.Marker}) || !in.Seed && len(chat.Seen()) != 0 {
		t.Fatal("incorrect delivery count after retry")
	}
	foreign := sideMessageCall(in.OtherSibling, in.Marker, "v5-foreign")
	entryResult(t, local.request(t, "POST", route, token, foreign, 200), true)
}

func (in entryProbe) verifyAccess(t *testing.T, local *nodeProcess, token, target, read string) {
	t.Helper()
	other := &nodeProcess{url: in.OtherRunner}
	route := "/mcp/sessions/" + in.Source
	list := entryCall(grants.ToolListSessions, map[string]any{})
	named := sideCreation()
	var receipt workspaceReceipt
	if json.Unmarshal([]byte(entryResult(t, local.request(t, "POST", route, token, named, 200), false)), &receipt) != nil || receipt.SessionID != target {
		t.Fatal("wrong side chat creation replay")
	}
	for _, body := range []string{read, list, named, entryCall(grants.ToolGetMessages, map[string]any{"sessionId": target}), sideMessageCall(in.Sibling, in.Marker, "v5-existing")} {
		local.request(t, "POST", "/mcp/sessions/"+in.OtherSource, token, body, 401)
		other.request(t, "POST", route, token, body, 401)
		other.request(t, "POST", "/mcp/sessions/"+in.OtherSource, token, body, 401)
	}
	answer := entryResult(t, local.request(t, "POST", route, token, list, 200), false)
	var page struct{ Sessions []struct{ SessionID string } }
	want := []string{in.Source, in.Sibling, target}
	if json.Unmarshal([]byte(answer), &page) != nil || len(page.Sessions) != len(want) {
		t.Fatal("unexpected session list")
	}
	for _, row := range page.Sessions {
		if !slices.Contains(want, row.SessionID) {
			t.Fatal("foreign or duplicate session")
		}
		want = slices.DeleteFunc(want, func(id string) bool { return id == row.SessionID })
	}
}

// Use identical cache coordinates on purpose. A second process must be
// able to read its own original bytes after the other entry wrote its hash.
func (in entryProbe) checkDelta(t *testing.T) {
	t.Helper()
	c := plugintest.OpenQueueRedis(t, os.Getenv("GRASP_REDIS_URL"), in.Identity)
	if c == nil {
		t.Fatal("Redis provider required")
	}
	if in.Seed {
		if err := c.PutDelta(t.Context(), "v5-session", "v5-turn", 1, []byte(in.Marker)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := c.ReadDeltas(t.Context(), "v5-session", "v5-turn", 1, 1)
	if err != nil || len(got) != 1 || string(got[0]) != in.Marker {
		t.Fatal("wrong installation delta")
	}
}

// Mirror the fenced checkpoint in TestHandoffTargetsPlatformPostgres. Only
// the Worker is synthetic. The live Server verifies the turn independently.
func (in entryProbe) grant(t *testing.T, writer *turnqueue.PendingStore, access *turnqueue.PlatformAccess, tools []string) string {
	t.Helper()
	turn := turnqueue.PlatformTurn{SessionID: in.Source, TurnID: uuid.NewString(), WorkerGeneration: "v5", Claim: uuid.NewString()}
	payload, err := json.Marshal(map[string]any{"ID": turn.TurnID, "WorkerGeneration": turn.WorkerGeneration,
		"Claim": turn.Claim, "HandoffDiscovery": true})
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Save(in.Source, []turnqueue.PendingTurn{{ID: turn.TurnID, Started: true, Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := writer.Save(in.Source, nil); err != nil {
			t.Error(err)
		}
	})
	turn.Epoch, err = writer.ActiveEpoch(t.Context(), in.Source, turn.TurnID, turn.Claim)
	if err != nil {
		t.Fatal(err)
	}
	token, err := access.Issue(t.Context(), turn, tools)
	if err != nil {
		t.Fatal(err)
	}
	return token.ForRunner()
}

func entryCall(name string, args map[string]any) string {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	return string(body)
}

func entryResult(t *testing.T, data string, deny bool) string {
	t.Helper()
	var rpc struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	if json.Unmarshal([]byte(data), &rpc) != nil || len(rpc.Result.Content) != 1 || rpc.Result.IsError != deny {
		t.Fatalf("unexpected V5 RPC result (expected denial=%t)", deny)
	}
	return rpc.Result.Content[0].Text
}
