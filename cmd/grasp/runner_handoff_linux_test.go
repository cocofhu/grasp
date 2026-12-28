package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// Use the private listener and a real issued turn for both registration
// and admission. The guest fixture only replaces the remote CLI and Gateway.
func registerHandoffVersion(t *testing.T, source runnerStart, rev int) attachments.FileRef {
	t.Helper()
	data := fmt.Sprintf("private content %d", rev)
	manifest := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"register_artifact","arguments":{"name":"doc.txt","operation_id":"v%d","sha256":"%x"}}}`, rev, sha256.Sum256([]byte(data)))
	req, err := http.NewRequestWithContext(t.Context(), "POST", source.endpoint, strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+source.token)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Grasp-Artifact", base64.RawURLEncoding.EncodeToString([]byte(manifest)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 {
		t.Fatal("registration failed", err)
	}
	var ref struct {
		attachments.FileRef
		VersionID string
	}
	if json.Unmarshal([]byte(handoffReply(t, string(raw), false)), &ref) != nil || ref.ID == "" || ref.Revision != rev || ref.VersionID != fmt.Sprintf("%s@%d", ref.ID, rev) {
		t.Fatal("wrong registration")
	}
	return ref.FileRef
}

func handoffReply(t *testing.T, body string, deny bool) string {
	t.Helper()
	var rpc struct {
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
	}
	if json.Unmarshal([]byte(body), &rpc) != nil || len(rpc.Result.Content) != 1 || rpc.Result.IsError != deny {
		t.Fatalf("unexpected MCP result, expected denial=%t: %s", deny, body)
	}
	return rpc.Result.Content[0].Text
}

func configureHandoffReceiver(t *testing.T, core *installationServices) modelrouting.Configuration {
	t.Helper()
	key, err := core.Agent.Credentials.Create(credentialapi.CredentialInput{
		Purpose: envauth.CredentialPurposeToolAuth, ToolID: "cursor", Name: "receiver", Value: "receiver-fixture",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := core.Agent.ModelConfigurations.Create(modelrouting.Configuration{
		Name: "Receiver", Backend: clicatalog.BackendCursor,
		Binding: modelrouting.Binding{Kind: modelrouting.BindingPlatform, CredentialID: key.ID, ModelID: "review-model"},
	})
	if err != nil {
		t.Fatal(err)
	}
	reviewer, ok := core.Agent.Catalog.Get("reviewer")
	if !ok {
		t.Fatal("missing reviewer")
	}
	reviewer.Capabilities = &grants.AgentCapabilities{Tools: []string{"list_artifacts", "get_artifact", grants.ToolCreateSession, grants.ToolSendMessage, grants.ToolListSessions, grants.ToolGetMessages}}
	reviewer.ModelBinding = modelrouting.ConfigurationReference(cfg.ID)
	if err := core.Agent.Catalog.Save(reviewer); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestRunnerSideChats(t *testing.T) {
	plugintest.Requires(t, "artifact")
	core, p, n, starts := runnerTurnFixture(t)
	ids := seedPlatformChats(t, core, p, []string{grants.ToolCreateSession, grants.ToolSendMessage, grants.ToolListSessions, grants.ToolGetMessages, "register_artifact", "get_artifact", "list_artifacts"}, "sender", "sibling", "other")
	if err := core.Storage.DB.Model(&conversationschema.Conversation{}).Where("id = ?", ids[2]).Update("space_id", "other-workspace").Error; err != nil {
		t.Fatal(err)
	}
	cfg := configureHandoffReceiver(t, core)
	from, err := p.sessions.Load(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	sent, err := p.sessions.QueueTurn(from.ID, "alice", opsapi.TurnInput{ClientMessageID: "origin", Text: "private source task"})
	if err != nil {
		t.Fatal(err)
	}
	source := awaitRunnerStart(t, starts, sent.UserMsgID)
	finish := sync.OnceFunc(func() { close(source.complete) })
	defer finish()
	rpc := func(id string, turn runnerStart, body string, deny bool) string {
		t.Helper()
		return handoffReply(t, n.request(t, "POST", "/mcp/sessions/"+id, turn.token, body, 200), deny)
	}
	call := func(body string, deny bool) string { return rpc(from.ID, source, body, deny) }
	list := func(id string, turn runnerStart) string {
		return n.request(t, "POST", "/mcp/sessions/"+id, turn.token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, 200)
	}
	id, create := checkSideChatCreation(t, p, from.ID, cfg, list(from.ID, source), call)
	sessions := entryCall(grants.ToolListSessions, map[string]any{})
	if out := call(sessions, false); !strings.Contains(out, ids[1]) || !strings.Contains(out, id) || strings.Contains(out, ids[2]) || strings.Contains(out, "private source task") {
		t.Fatal("invalid discovery", out)
	}
	registerHandoffVersion(t, source, 1)
	v2 := registerHandoffVersion(t, source, 2)
	registerHandoffVersion(t, source, 3)
	body := sideMessageCall(id, "review", "one")
	rejectHandoffReceipts(t, core, func() { call(body, true); call(sideMessageCall(id, "review", "two"), true) })
	if rows, err := p.sessions.Messages(id, "alice"); err != nil || len(rows) != 0 {
		t.Fatal("rejected message published")
	}
	first := call(body, false)
	if first != call(body, false) {
		t.Fatal("duplicate admission")
	}
	call(sideMessageCall(id, "changed", "one"), true)
	receiver := admittedReceiver(t, p, starts, first, id)
	done := sync.OnceFunc(func() { close(receiver.complete) })
	defer done()
	side := func(body string, deny bool) string { return rpc(id, receiver, body, deny) }
	for _, tool := range []string{grants.ToolSendMessage, grants.ToolCreateSession} {
		if strings.Contains(list(id, receiver), tool) {
			t.Fatal("side chat advertised parent-only tool", tool)
		}
	}
	side(create, true)
	side(sideMessageCall(from.ID, "reply", "reverse"), true)
	side(sideMessageCall(ids[1], "sibling", "sibling"), true)
	if out := side(sessions, false); strings.Contains(out, ids[1]) || !strings.Contains(out, from.ID) {
		t.Fatal("side saw a sibling", out)
	}
	read := func(target, after string) string {
		return entryCall(grants.ToolGetMessages, map[string]any{"sessionId": target, "limit": 1, "after": after})
	}
	side(read(ids[1], ""), true)
	call(read(ids[2], ""), true)
	call(sideMessageCall(ids[2], "foreign", "invalid"), true)
	call(sideMessageCall(id, "/new", "slash"), true)
	call(read(id, sent.UserMsgID), true)
	if out := side(read(from.ID, ""), false); !strings.Contains(out, "private source task") {
		t.Fatal("cannot read parent", out)
	}
	var page struct {
		NextAfter string
		Busy      bool
		Messages  []struct{ Content string }
	}
	if err := json.Unmarshal([]byte(call(read(id, ""), false)), &page); err != nil || !page.Busy || len(page.Messages) != 1 || page.Messages[0].Content != "review" || page.NextAfter == "" {
		t.Fatalf("first poll: %+v %v", page, err)
	}
	cursor := page.NextAfter
	if out := call(read(id, cursor), false); !strings.Contains(out, `"messages":[]`) {
		t.Fatal("repeated poll", out)
	}
	checkHandoffReceiver(t, n, receiver, source, sideMessageCall(ids[1], "forward", "forward"), id, v2)
	done()
	waitRunnerSettled(t, id)
	if first != call(body, false) {
		t.Fatal("completion lost receipt")
	}
	if err := json.Unmarshal([]byte(call(read(id, cursor), false)), &page); err != nil || page.Busy || len(page.Messages) != 1 || page.NextAfter == cursor {
		t.Fatalf("final poll: %+v %v", page, err)
	}
	checkReceiverExecution(t, p, core, id, from.CurrentConfigurationID, cfg)
	finish()
	waitRunnerSettled(t, from.ID)
}

// Simulate loss of both receipt writes. Neither request may start a worker.
func rejectHandoffReceipts(t *testing.T, core *installationServices, attempt func()) {
	t.Helper()
	db := core.Storage.DB
	for _, sql := range []string{
		"CREATE SEQUENCE receipt_attempts",
		"CREATE FUNCTION reject_receipt() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM nextval('receipt_attempts'); RETURN NULL; END $$",
		"CREATE TRIGGER reject_receipt BEFORE INSERT ON chat_receipts FOR EACH ROW EXECUTE FUNCTION reject_receipt()",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	attempt()
	var count int
	if err := db.Raw("SELECT last_value FROM receipt_attempts").Scan(&count).Error; err != nil || count != 2 {
		t.Fatalf("expected two failed receipt writes, got %d: %v", count, err)
	}
	if err := db.Exec("DROP TRIGGER reject_receipt ON chat_receipts").Error; err != nil {
		t.Fatal(err)
	}
}

func admittedReceiver(t *testing.T, p *projectServices, starts <-chan runnerStart, first, id string) runnerStart {
	t.Helper()
	var receipt workspaceReceipt
	if json.Unmarshal([]byte(first), &receipt) != nil || receipt.SessionID != id || receipt.MessageID == "" || receipt.Status != "queued" {
		t.Fatal("wrong admission")
	}
	ack, err := p.sessions.MessageReceipt(t.Context(), id, "alice", receipt.ClientMessageID)
	if err != nil || ack.State != opsapi.ReceiptAccepted || ack.UserMsgID != receipt.MessageID {
		t.Fatal("missing target receipt", err)
	}
	return awaitRunnerStart(t, starts, ack.UserMsgID)
}

func checkReceiverExecution(t *testing.T, p *projectServices, core *installationServices, id, sourceCfg string, cfg modelrouting.Configuration) {
	t.Helper()
	rows, err := p.sessions.Messages(id, "alice")
	if err != nil || len(rows) != 2 || rows[0].Content != "review" {
		t.Fatal("unexpected task or duplicate delivery", err)
	}
	exec := rows[1].Execution
	if exec == nil || exec.AgentName != "reviewer" || exec.ConfigurationID != cfg.ID || exec.ModelID != cfg.Binding.ModelID || exec.ConfigurationID == sourceCfg {
		t.Fatalf("wrong recipient execution: %+v", exec)
	}
	actual, err := core.Agent.ModelConfigurations.Get(exec.ConfigurationID)
	if err != nil || actual.Binding.CredentialID != cfg.Binding.CredentialID {
		t.Fatal("wrong recipient credential", err)
	}
}

func checkHandoffReceiver(t *testing.T, n *nodeProcess, receiver, source runnerStart, forward, id string, v2 attachments.FileRef) {
	t.Helper()
	path := "/mcp/sessions/" + id
	if receiver.token == source.token || receiver.endpoint != n.url+path {
		t.Fatal("source scope leaked")
	}
	files := runnerArtifactCatalog(t, n, path, receiver.token)
	if len(files) != 1 {
		t.Fatalf("target saw %v", files)
	}
	for _, file := range files {
		if !file.Local || file.ID != v2.ID || file.Revision != 3 {
			t.Fatalf("unexpected version: %+v", file)
		}
	}
	// Exercise the exact shared revision with the recipient's own Runner token.
	get := func(revision int, deny bool) string {
		t.Helper()
		body := entryCall("get_artifact", map[string]any{"artifact_id": fmt.Sprintf("%s@%d", v2.ID, revision)})
		return handoffReply(t, n.request(t, "POST", path, receiver.token, body, 200), deny)
	}
	var manifest struct {
		ArtifactID, SHA256 string
		Revision           int
	}
	want := fmt.Sprintf("%x", sha256.Sum256([]byte("private content 2")))
	if json.Unmarshal([]byte(get(2, false)), &manifest) != nil || manifest.ArtifactID != v2.ID || manifest.Revision != v2.Revision || manifest.SHA256 != want {
		t.Fatal("wrong shared version at the receiving Runner")
	}
	get(3, false)
	get(4, true)
	// The receiving chat is itself authorized for both tools but cannot
	// delegate a received version to a third chat.
	handoffReply(t, n.request(t, "POST", path, receiver.token, forward, 200), true)
}

func checkSideChatCreation(t *testing.T, p *projectServices, from string, cfg modelrouting.Configuration, tools string, call func(string, bool) string) (string, string) {
	parent, err := p.sessions.Load(from)
	if err != nil {
		t.Fatal(err)
	}
	t.Helper()
	for _, tool := range []string{"workspace_create", "agent_handoff", "list_handoff_targets", "share_artifact"} {
		if strings.Contains(tools, tool) {
			t.Fatal("retired tool advertised", tool)
		}
		call(entryCall(tool, map[string]any{}), true)
	}
	create := entryCall(grants.ToolCreateSession, map[string]any{"requestId": "child", "agentName": "reviewer", "title": "Code review", "configurationId": cfg.ID, "modelId": cfg.Binding.ModelID})
	for _, args := range []map[string]any{
		{"agentName": "reviewer", "requestId": "invalid", "spaceId": "another"},
		{"agentName": "reviewer", "requestId": "invalid", "prompt": "not sent"},
		{"agentName": "unconfigured", "requestId": "invalid"},
		{"agentName": "reviewer", "requestId": "invalid", "modelId": "unknown"},
	} {
		call(entryCall(grants.ToolCreateSession, args), true)
	}
	created := call(create, false)
	var receipt workspaceReceipt
	if json.Unmarshal([]byte(created), &receipt) != nil || receipt.SessionID == "" || call(create, false) != created {
		t.Fatal("unstable creation", created)
	}
	id := receipt.SessionID
	child, err := p.sessions.Load(id)
	if err != nil || child.SourceSessionID != parent.ID || child.SpaceID != parent.SpaceID || child.WorkDir != parent.WorkDir || child.ChatID == parent.ChatID {
		t.Fatal("invalid side session", err)
	}
	if rows, err := p.sessions.Messages(id, "alice"); err != nil || len(rows) != 0 {
		t.Fatal("new chat should be empty")
	}
	return id, create
}

// The packaged Runner starts both native clients, each with a separate
// stdio adapter. Only the provider CLI and the infrastructure are fixtures.
func TestIsolatedRunnerSideChats(t *testing.T) {
	plugintest.Requires(t, "artifact")
	testRunner(t, grants.ToolCreateSession, nil, func(t *testing.T, root string, core *installationServices, p *projectServices) {
		id := createPlatformChats(t, core, p, "main")[0]
		row, err := p.sessions.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(runnerGuestDir(root, row.WorkDir), 0700); err != nil {
			t.Fatal(err)
		}
		_, err = p.sessions.QueueTurn(id, "alice", opsapi.TurnInput{ClientMessageID: "main-input", Text: "review this file"})
		if err != nil {
			t.Fatal(err)
		}
		sandboxtest.WaitForWithin(t, "parent polling the child", 60*time.Second, func() bool {
			rows, err := p.sessions.Messages(id, "alice")
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) < 2 {
				return false
			}
			if rows[1].Error != "" || len(rows) != 2 {
				t.Fatal("unexpected main transcript", rows[1].Error)
			}
			return rows[1].Content == "side chat verified"
		})
		group, err := p.sessions.ChatGroup(t.Context(), id)
		if err != nil || len(group) != 2 || group[0].ID != id {
			t.Fatal("unexpected chat group", err)
		}
		child, err := p.sessions.Messages(group[1].ID, "alice")
		if err != nil || len(child) != 2 || child[0].Content != "inspect" || child[1].Content != "review complete" {
			t.Fatal("wrong side chat messages", err)
		}
		waitRunnerSettled(t, id, group[1].ID)
	})
}
