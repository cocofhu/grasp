package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	credentialapi "github.com/cocofhu/grasp/plugins/agent/credentials/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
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
	var ref attachments.FileRef
	if json.Unmarshal([]byte(handoffReply(t, string(raw), false)), &ref) != nil || ref.ID == "" || ref.Revision != rev {
		t.Fatal("wrong registration")
	}
	return ref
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
	reviewer.Capabilities = &grants.AgentCapabilities{Tools: []string{"list_artifacts", "get_artifact", grants.ToolAgentHandoff, grants.ToolShareArtifact}}
	reviewer.ModelBinding = modelrouting.ConfigurationReference(cfg.ID)
	if err := core.Agent.Catalog.Save(reviewer); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestRunnerHandoffVersions(t *testing.T) {
	plugintest.Requires(t, "artifact")
	core, p, n, starts := runnerTurnFixture(t)
	ids := seedPlatformChats(t, core, p, []string{grants.ToolAgentHandoff, grants.ToolShareArtifact, "register_artifact"}, "sender", "other")
	cfg := configureHandoffReceiver(t, core)
	from, err := p.sessions.Load(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	target, err := p.sessions.Create(t.Context(), "alice", opsapi.CreateInput{ProjectID: from.ProjectID, RequestID: "receiver", AgentName: "reviewer"})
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
	path := "/mcp/sessions/" + from.ID
	list := n.request(t, "POST", path, source.token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, 200)
	if !strings.Contains(list, `"name":"agent_handoff"`) || strings.Contains(list, `"name":"list_handoff_targets"`) {
		t.Fatal("handoff and discovery are separate grants")
	}
	v1 := registerHandoffVersion(t, source, 1)
	v2 := registerHandoffVersion(t, source, 2)
	v3 := registerHandoffVersion(t, source, 3)
	store := core.Http.Handlers.SessionArtifacts.(attachments.Service)
	if err := store.SetShare(t.Context(), "alice", from.ID, target.ID, v1, false); err != nil {
		t.Fatal(err)
	}
	check := func(ref attachments.FileRef, ids ...string) {
		t.Helper()
		got, err := store.ShareTargets(t.Context(), "alice", from.ID, ref)
		if err != nil || !slices.Equal(got, ids) {
			t.Fatalf("v%d grants %v, want %v: %v", ref.Revision, got, ids, err)
		}
	}
	task := func(destination string, refs ...attachments.FileRef) string {
		encoded, err := json.Marshal(refs)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"agent_handoff","arguments":{%s,"prompt":"review","requestId":"one","artifacts":%s}}}`, destination, encoded)
	}
	existing := fmt.Sprintf(`"targetSessionId":%q`, target.ID)
	body := task(existing, v1, v2)
	call := func(request string, deny bool) string {
		t.Helper()
		return handoffReply(t, n.request(t, "POST", path, source.token, request, 200), deny)
	}
	rejectHandoffReceipts(t, core, func() {
		call(body, true)
		call(task(`"agentName":"reviewer"`, v2), true)
	})
	check(v1, target.ID)
	check(v2)
	if rows, err := p.sessions.Messages(target.ID, "alice"); err != nil || len(rows) != 0 {
		t.Fatal("failed handoff published a message")
	}
	rejectLastShare(t, core, func() { call(task(existing, v1, v2, v3), true) })
	check(v1, target.ID)
	check(v2)
	check(v3)
	call(task(existing, v2, attachments.FileRef{ID: v2.ID, Revision: 4}), true)
	check(v2)
	first := call(body, false)
	if first != call(body, false) {
		t.Fatal("different receipt after lost reply")
	}
	call(task(existing, v3), true)
	check(v1, target.ID)
	check(v2, target.ID)
	check(v3)
	receiver := admittedReceiver(t, p, starts, first, target.ID)
	checkHandoffReceiver(t, n, receiver, source, task(fmt.Sprintf(`"targetSessionId":%q`, ids[1]), v2), target.ID, v2)
	close(receiver.complete)
	waitRunnerSettled(t, target.ID)
	if err := store.SetShare(t.Context(), "alice", from.ID, target.ID, v2, true); err != nil {
		t.Fatal(err)
	}
	if first != call(body, false) {
		t.Fatal("completion lost receipt")
	}
	check(v2)
	checkReceiverExecution(t, p, core, target.ID, from.CurrentConfigurationID, v2, cfg)
	named := strings.Replace(task(`"agentName":"reviewer"`, v3), `"one"`, `"new-chat"`, 1)
	check(v3, checkNewReceiver(t, p, starts, target.ID, named, call))
	finish()
	waitRunnerSettled(t, from.ID)
}

// Retrying a named handoff must reuse the same chat and the exact grant,
// even after the first task finishes.
func checkNewReceiver(t *testing.T, p *projectServices, starts <-chan runnerStart, existing, named string, call func(string, bool) string) string {
	t.Helper()
	created := call(named, false)
	var info struct{ TargetSessionID string }
	if json.Unmarshal([]byte(created), &info) != nil || info.TargetSessionID == existing || info.TargetSessionID == "" {
		t.Fatal("missing new receiver")
	}
	child := admittedReceiver(t, p, starts, created, info.TargetSessionID)
	close(child.complete)
	waitRunnerSettled(t, info.TargetSessionID)
	if call(named, false) != created {
		t.Fatal("created a second receiver")
	}
	return info.TargetSessionID
}

// Skip the third grant only after seeing the uncommitted second grant.
// A silent zero-row insert must abort the whole admission.
func rejectLastShare(t *testing.T, core *installationServices, attempt func()) {
	t.Helper()
	db := core.Storage.DB
	for _, sql := range []string{
		`CREATE FUNCTION reject_share() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.revision = 3 AND EXISTS (
				SELECT 1 FROM artifact_shares WHERE artifact_id = NEW.artifact_id
				AND target_session_id = NEW.target_session_id AND revision = 2
			) THEN
				RETURN NULL;
			END IF;
			RETURN NEW;
		END $$`,
		"CREATE TRIGGER reject_share BEFORE INSERT ON artifact_shares FOR EACH ROW EXECUTE FUNCTION reject_share()",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	attempt()
	if err := db.Exec("DROP TRIGGER reject_share ON artifact_shares").Error; err != nil {
		t.Fatal(err)
	}
}

// PostgreSQL sequences are not rolled back. Count both attempts to ensure
// each one reached receipt insertion after the grant was written.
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
	var receipt struct{ TargetSessionID, HandoffID, Status string }
	if json.Unmarshal([]byte(first), &receipt) != nil || receipt.TargetSessionID != id || receipt.HandoffID == "" || receipt.Status != "queued" {
		t.Fatal("wrong admission")
	}
	ack, err := p.sessions.MessageReceipt(t.Context(), id, "alice", receipt.HandoffID)
	if err != nil || ack.State != opsapi.ReceiptAccepted {
		t.Fatal("missing target receipt", err)
	}
	return awaitRunnerStart(t, starts, ack.UserMsgID)
}

func checkReceiverExecution(t *testing.T, p *projectServices, core *installationServices, id, sourceCfg string, v2 attachments.FileRef, cfg modelrouting.Configuration) {
	t.Helper()
	rows, err := p.sessions.Messages(id, "alice")
	if err != nil || len(rows) != 2 || !strings.HasPrefix(rows[0].Content, "review") || strings.Contains(rows[0].Content, "private") || strings.Contains(rows[0].Content, "_artifact") || !strings.Contains(rows[0].Content, v2.ID) || !strings.Contains(rows[0].Content, `"revision":2`) {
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
	if len(files) != 2 {
		t.Fatalf("target saw %v", files)
	}
	for _, file := range files {
		if !file.Shared || file.ID != v2.ID || file.Revision > 2 {
			t.Fatalf("unexpected version: %+v", file)
		}
	}
	// Exercise the exact shared revision with the recipient's own Runner token.
	get := func(revision int, deny bool) string {
		t.Helper()
		body := entryCall("get_artifact", map[string]any{"artifact_id": v2.ID, "revision": revision})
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
	get(3, true)
	// The receiving chat is itself authorized for both tools but cannot
	// delegate a received version to a third chat.
	handoffReply(t, n.request(t, "POST", path, receiver.token, forward, 200), true)
}
