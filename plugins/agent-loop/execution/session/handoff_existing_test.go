package session

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	messageapi "github.com/cocofhu/grasp/plugins/conversation/records/api/message"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationturn "github.com/cocofhu/grasp/plugins/conversation/records/api/turn"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

type sendReceipt struct {
	TargetSessionID string                               `json:"sessionId"`
	HandoffID       string                               `json:"messageId"`
	Status          messageapi.ConversationMessageStatus `json:"status"`
}
type handoffEntry struct {
	s              *Service
	source, target *conversationapi.Session
	host           *mcp.Host
	token          string
	end            func()
	gate           *gateChat
}

func newHandoffEntry(t *testing.T, postgres bool) *handoffEntry {
	t.Helper()
	f := prepareHandoffEntry(t, postgres)
	f.start(t, false)
	return f
}

func prepareHandoffEntry(t *testing.T, postgres bool) *handoffEntry {
	t.Helper()
	var db *gorm.DB
	if postgres {
		db = streamDB(t)
	} else {
		db = newTestDB(t)
	}
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	s, _, fg, _, _ := openConversationFixture(t, db, port, 2, nil)
	fg.RuntimeBinding = "launch"
	_, source := readySourceOn(t, s)
	target := streamChatRow(t, s, source.ProjectID)
	setGrants(t, s, grantsapi.ToolListSessions, grantsapi.ToolSendMessage, "get_history")
	s.platform = BindingLookup{ChatBinding: s.ChatBinding, Residents: s.residentRecords, Agents: s.agents, CheckMembership: s.authorize}.PlatformAccess(db, fg.Client())
	host := bindHandoffHost(t, s)
	gate := newGateChat(false)
	s.SetChatterForTest(gate)
	return &handoffEntry{s: s, source: source, target: target, host: host, gate: gate}
}

// Issue only after all test databases are ready. These synthetic source
// turns have no worker to renew their ordinary execution lease.
func (f *handoffEntry) start(t *testing.T, embedded bool) {
	t.Helper()
	token, end := targetGrant(t, f.s, f.s.platform, f.source.ID, embedded)
	var once sync.Once
	f.token, f.end = token, func() { once.Do(end) }
	t.Cleanup(f.end)
}

func bindHandoffHost(t *testing.T, s *Service) *mcp.Host {
	t.Helper()
	host := mcp.NewTransport()
	inputs := host.ToolInputs()
	inputs.AgentLoop.CreateSession = s.CreateSessionTool
	inputs.AgentLoop.GetMessages = s.GetMessagesTool
	inputs.AgentLoop.SendMessage = s.SendMessageTool
	inputs.AgentLoop.ListSessions = s.ListSessionsTool
	if err := host.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	if err := host.BindPlatform(s.platform.BindCall); err != nil {
		t.Fatal(err)
	}
	s.requireTool = host.RequireTool
	return host
}

func (f *handoffEntry) post(ctx context.Context, host *mcp.Host, token, target, request string) (int, string) {
	envelope := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"send_message","arguments":{"sessionId":%q,"requestId":%q,"message":"review"}}}`, target, request)
	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(mcp.RunnerContext(ctx), http.MethodPost, "/mcp/sessions/"+f.source.ID, strings.NewReader(envelope))
	host.ServeSessionHTTP(w, req, f.source.ID, token)
	return w.Code, w.Body.String()
}

func (f *handoffEntry) call(t *testing.T, host *mcp.Host, target, request string, deny bool) sendReceipt {
	t.Helper()
	status, body := f.post(t.Context(), host, f.token, target, request)
	var rpc struct {
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
	}
	if status != 200 || json.Unmarshal([]byte(body), &rpc) != nil || len(rpc.Result.Content) != 1 || rpc.Result.IsError != deny || strings.Contains(body, f.token) {
		t.Errorf("handoff status=%d denied=%v, want denied=%v: %s", status, rpc.Result.IsError, deny, body)
		return sendReceipt{}
	}
	var receipt sendReceipt
	if !deny && (json.Unmarshal([]byte(rpc.Result.Content[0].Text), &receipt) != nil || receipt.Status != messageapi.ConversationMessageStatusQueued || receipt.TargetSessionID != target || uuid.Validate(receipt.HandoffID) != nil) {
		t.Errorf("invalid handoff receipt: %+v", receipt)
	}
	return receipt
}

func TestExistingHandoffEntriesPostgres(t *testing.T) {
	a, b := prepareHandoffEntry(t, true), prepareHandoffEntry(t, true)
	// First prove that both destinations accept a valid existing-chat call
	// with no agentName. Use a fresh request key for denials so a previous
	// digest conflict cannot mask an authorization failure.
	for _, f := range []*handoffEntry{a, b} {
		f.start(t, false)
		f.call(t, f.host, f.target.ID, "local", false)
		waitFor(t, "local handoff", f.s.findQueue(f.target.ID).Idle)
		if !slices.Equal(f.gate.snapshot(), []string{"review"}) {
			t.Fatal("unexpected prompts")
		}
	}
	for _, pair := range [][2]*handoffEntry{{a, b}, {b, a}} {
		here, other := pair[0], pair[1]
		here.call(t, here.host, other.target.ID, "stable", true)
		if status, _ := here.post(t.Context(), here.host, other.token, here.target.ID, "stable"); status != 401 {
			t.Fatal("foreign bearer accepted")
		}
		if status, _ := here.post(tenant.Bind(t.Context(), tenant.Principal{TenantID: "foreign", Subject: "alice"}), here.host, here.token, here.target.ID, "stable"); status != 401 {
			t.Fatal("foreign installation accepted")
		}
		if here.gate.count() != 1 {
			t.Fatal("denial dispatched work")
		}
	}
	for _, f := range []*handoffEntry{a, b} {
		f.call(t, f.host, f.target.ID, "stable", false)
		waitFor(t, "local retry", f.s.findQueue(f.target.ID).Idle)
		if !slices.Equal(f.gate.snapshot(), []string{"review", "review"}) {
			t.Fatal("denied request consumed the retry")
		}
		f.end()
		if status, _ := f.post(t.Context(), f.host, f.token, f.target.ID, "later"); status != 401 {
			t.Fatal("retired bearer accepted")
		}
	}
}

func TestEmbeddedHandoffDenied(t *testing.T) {
	f := prepareHandoffEntry(t, false)
	f.start(t, true)
	f.call(t, f.host, f.target.ID, "embedded", true)
	if f.gate.count() != 0 {
		t.Fatal("embedded handoff reached the queue")
	}
}

func TestExistingHandoffForwardedFIFO(t *testing.T) {
	f := newHandoffEntry(t, false)
	peer, _ := newSiblingController(t, f.s)
	peer.platform = f.s.platform
	host := bindHandoffHost(t, peer)
	peer.RestoreQueuedTurns()
	t.Cleanup(peer.StopQueueEdits)
	gate := newGateChat(true)
	release := sync.OnceFunc(gate.release)
	defer release()
	f.s.SetChatterForTest(gate)
	id := f.target.ID
	for _, text := range []string{"first", "second"} {
		if _, err := f.s.SendWithReferences(id, "alice", text, nil, nil); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "active target", gate.started)
	}
	// Send through the peer first. Its local queue must not dispatch.
	receipt := f.call(t, host, id, "forward", false)
	if replay := f.call(t, f.host, id, "forward", false); replay != receipt {
		t.Fatal("different receipt at owner")
	}
	if total, started := pendingTurnCount(t, f.s, id); total != 3 || started != 1 || gate.count() != 1 {
		t.Fatalf("queue depth %d/%d, calls %v", total, started, gate.snapshot())
	}
	if rows, err := f.s.Messages(id, "alice"); err != nil || len(rows) != 1 || rows[0].Content != "first" {
		t.Fatal("waiter published early", err, len(rows))
	}
	release()
	waitFor(t, "drained FIFO", f.s.findQueue(id).Idle)
	if !slices.Equal(gate.snapshot(), []string{"first", "second", "review"}) {
		t.Fatalf("order %v", gate.snapshot())
	}
}

func TestExistingHandoffConcurrentReplay(t *testing.T) {
	f := newHandoffEntry(t, true)
	peer, _ := newSiblingController(t, f.s)
	peer.platform = f.s.platform
	host := bindHandoffHost(t, peer)
	peer.SetChatterForTest(f.gate)
	t.Cleanup(peer.StopQueueEdits)
	var wg sync.WaitGroup
	results := make([]sendReceipt, 8)
	for i := range results {
		wg.Go(func() { results[i] = f.call(t, []*mcp.Host{host, f.host}[i%2], f.target.ID, "same", false) })
	}
	wg.Wait()
	for _, r := range results {
		if r != results[0] || r.HandoffID == "" {
			t.Fatal("unstable concurrent receipt")
		}
	}
	waitFor(t, "admitted turn", func() bool { return f.s.ActiveCount()+peer.ActiveCount() == 0 })
	other := streamChatRow(t, f.s, f.source.ProjectID)
	f.call(t, host, other.ID, "same", true)
	ctx, _, err := f.s.platform.BindCall(t.Context(), f.source.ID, f.token)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{
		{"requestId": "same", "agentName": "agentA", "message": "review"},
		{"requestId": "same", "sessionId": f.target.ID, "message": "changed"},
	} {
		if _, failed := f.s.SendMessageTool(ctx, toolapi.Invocation{SessionID: f.source.ID, Token: f.token, Arguments: args}); !failed {
			t.Fatal("changed request was accepted")
		}
	}
	if replay := f.call(t, host, f.target.ID, "same", false); replay != results[0] || f.gate.count() != 1 {
		t.Fatal("receipt lost after completion")
	}
	// gateChat emits no assistant content. Only the admitted input is visible.
	if rows, err := f.s.Messages(f.target.ID, "alice"); err != nil || len(rows) != 1 || rows[0].Content != "review" {
		t.Fatalf("unexpected transcript length %d: %v", len(rows), err)
	}
}

func TestExistingHandoffRequiresEligibleTarget(t *testing.T) {
	f := newHandoffEntry(t, false)
	f.call(t, f.host, f.source.ID, "no", true)
	for _, change := range []func(*conversationapi.Session){
		func(row *conversationapi.Session) { row.UserID = "bob" },
		func(row *conversationapi.Session) { row.ProjectID = "other" },
		func(row *conversationapi.Session) { row.ChatID = f.source.ChatID },
		func(row *conversationapi.Session) { row.SandboxID++ },
		func(row *conversationapi.Session) { row.Status = sessionstate.Closed },
		func(row *conversationapi.Session) { row.WorkspaceDeleted = true },
		func(row *conversationapi.Session) { row.SpaceID = "removed" },
		func(row *conversationapi.Session) { row.CurrentConfigurationID = "missing" },
	} {
		row := *f.target
		row.ID, row.ChatID = uuid.NewString(), uuid.NewString()
		change(&row)
		if err := f.s.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
		f.call(t, f.host, row.ID, "no", true)
	}
	args := map[string]any{"requestId": "review-2", "sessionId": f.target.ID, "message": "review"}
	ctx, _, err := f.s.platform.BindCall(t.Context(), f.source.ID, f.token)
	if err != nil {
		t.Fatal(err)
	}
	call := toolapi.Invocation{SessionID: f.source.ID, Token: f.token, Arguments: args, Restricted: true}
	if _, failed := f.s.SendMessageTool(ctx, call); !failed {
		t.Fatal("restricted call accepted")
	}
	call.Restricted = false
	if _, failed := f.s.SendMessageTool(t.Context(), call); !failed {
		t.Fatal("unbound handoff accepted")
	}
	setGrants(t, f.s, grantsapi.ToolListSessions)
	f.call(t, f.host, f.target.ID, "revoked", true)
	if f.gate.count() != 0 {
		t.Fatal("denied input dispatched")
	}
}

func TestSendMessageRejectsArtifactsBeforeAdmission(t *testing.T) {
	f := newHandoffEntry(t, false)
	ctx, _, err := f.s.platform.BindCall(t.Context(), f.source.ID, f.token)
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{
		"requestId": "review-2", "sessionId": f.target.ID, "message": "review",
		"artifacts": []any{map[string]any{"artifactId": "item", "revision": json.Number("1")}},
	}
	call := toolapi.Invocation{SessionID: f.source.ID, Token: f.token, Arguments: args}
	if text, failed := f.s.SendMessageTool(ctx, call); !failed || text != badSessionInput {
		t.Fatalf("unexpected response to an extra field: %q, failed=%v", text, failed)
	}
	if rows, err := f.s.Messages(f.target.ID, f.target.UserID); err != nil || len(rows) != 0 {
		t.Fatalf("rejected input left %d messages: %v", len(rows), err)
	}
	if total, _ := pendingTurnCount(t, f.s, f.target.ID); total != 0 || f.gate.count() != 0 {
		t.Fatalf("rejected input left %d pending turns, %d dispatches", total, f.gate.count())
	}
	// A rejected request must leave the idempotency key available.
	f.call(t, f.host, f.target.ID, "review-2", false)
	waitFor(t, "valid message", f.s.findQueue(f.target.ID).Idle)
	if f.gate.count() != 1 {
		t.Fatalf("expected one dispatch, got %d", f.gate.count())
	}
}

func TestExistingHandoffReview(t *testing.T) {
	f := newHandoffEntry(t, false)
	id := f.target.ID
	queue := f.s.runtime.PendingStore().Fenced()
	head := turnqueue.PendingTurn{ID: "held", Started: true, Payload: []byte(`{"ID":"held","Claim":"claim"}`)}
	if err := queue.Save(id, []turnqueue.PendingTurn{head}); err != nil {
		t.Fatal(err)
	}
	calls := []turnqueue.ActionEvidence{{Action: conversationturn.Action{Kind: conversationturn.ActionHandoff, CallID: "uncertain"}}}
	if err := queue.CheckpointActions(t.Context(), id, "held", "claim", calls); err != nil {
		t.Fatal(err)
	}
	if err := queue.Save(id, nil); err != nil {
		t.Fatal(err)
	}
	f.call(t, f.host, id, "resume", true)
	if review, err := queue.ActionReview(t.Context(), id); err != nil || review == nil || review.TurnID != "held" || review.Waiting != 0 || f.gate.count() != 0 {
		t.Fatal("review bypassed", err)
	}
	if ok, err := f.s.DecideActionReview(t.Context(), id, "alice", "held", conversationturn.ReviewContinue); err != nil || !ok {
		t.Fatal(err)
	}
	f.call(t, f.host, id, "resume", false)
	waitFor(t, "review released", f.s.findQueue(id).Idle)
	if f.gate.count() != 1 {
		t.Fatal("retry did not run exactly once")
	}
}
