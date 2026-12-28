package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	"github.com/cocofhu/grasp/plugins/storage/tenant"
)

func TestHandoffTargets(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, grantsapi.ToolListHandoffTargets)
	create := func(id string, change func(*conversationapi.Session)) {
		t.Helper()
		row := *source
		row.ID, row.ChatID, row.Title = id, uuid.NewString(), "Same %_ title"
		if change != nil {
			change(&row)
		}
		if err := s.CreateSession(&row); err != nil {
			t.Fatal(err)
		}
	}
	create("a", func(r *conversationapi.Session) { r.UserID = "bob" })
	create("b", func(r *conversationapi.Session) { r.ProjectID = "elsewhere" })
	create("c", func(r *conversationapi.Session) { r.WorkspaceDeleted = true })
	create("d", func(r *conversationapi.Session) { r.SpaceID = "removed" })
	create("e", func(r *conversationapi.Session) { r.ChatID = "" })
	create("f", func(r *conversationapi.Session) { r.SandboxID++ })
	create("g", func(r *conversationapi.Session) { r.AgentName = "removed" })
	create("h", func(r *conversationapi.Session) { r.CurrentConfigurationID = "removed" })
	for _, state := range []sessionstate.Status{sessionstate.Starting, sessionstate.Closing, sessionstate.Closed, sessionstate.Error} {
		create("i-"+string(state), func(r *conversationapi.Session) { r.Status = state })
	}
	create("j", nil)
	// More than a full scan batch separates two matching, eligible IDs.
	for i := range 65 {
		create(fmt.Sprintf("k-%02d", i), func(r *conversationapi.Session) { r.Title = "something else" })
	}
	create("z", nil)
	if err := s.db.Create(&conversationschema.ConversationMessage{
		SessionID: "j", ID: "private", Role: "assistant", Content: "private message",
		Events: []json.RawMessage{json.RawMessage(`{"tool":"private output"}`)},
	}).Error; err != nil {
		t.Fatal(err)
	}
	in := toolapi.Invocation{SessionID: source.ID, Token: fixtureBearer(source.ChatID)}
	check := func(args map[string]any, want string) {
		t.Helper()
		in.Arguments = args
		if result, failed := s.ListHandoffTargets(t.Context(), in); failed || result != want {
			t.Fatalf("query %v: got %s, want %s", args, result, want)
		}
	}
	const last = `{"targets":[{"sessionId":"z","title":"Same %_ title","available":true}]}`
	check(map[string]any{"query": "  SAME ", "limit": json.Number("1")}, `{"targets":[{"sessionId":"j","title":"Same %_ title","available":true}],"nextAfter":"j"}`)
	check(map[string]any{"query": "%_", "after": "j", "limit": json.Number("1")}, last)
	check(map[string]any{"query": "z"}, last)
	for _, query := range []string{"private", "elsewhere", "bob", source.ID, "not found"} {
		check(map[string]any{"query": query}, `{"targets":[]}`)
	}
	if err := s.db.Where("id = ?", "j").Delete(&conversationschema.Conversation{}).Error; err != nil {
		t.Fatal(err)
	}
	check(map[string]any{"query": "%_", "after": "j"}, last)
	check(map[string]any{"query": "same"}, last)
	in.Restricted = true
	assertTargetDenied(t, s, t.Context(), in)
	in.Restricted = false
	assertTargetDenied(t, s, tenant.Bind(t.Context(), tenant.Principal{TenantID: "foreign", Subject: source.UserID}), in)
	original := s.requireTool
	checks := 0
	s.requireTool = func(ctx context.Context, id, token, tool string) error {
		checks++
		if checks == 2 {
			return errors.New("turn ended during lookup")
		}
		return original(ctx, id, token, tool)
	}
	assertTargetDenied(t, s, t.Context(), in)
	if checks != 2 {
		t.Fatal("missing final grant check")
	}
}

func assertTargetDenied(t *testing.T, s *Service, ctx context.Context, in toolapi.Invocation) {
	t.Helper()
	if result, failed := s.ListHandoffTargets(ctx, in); !failed || strings.Contains(result, "targets") {
		t.Fatalf("unexpected disclosure: %s", result)
	}
}

// Use the actual FIFO, platform verifier, Agent catalog, project resolver and
// Runner transport policy. The fixture supplies only the sandbox and CLI.
func TestHandoffTargetsPlatformPostgres(t *testing.T) {
	db := streamDB(t)
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	s, _, fg, _, _ := openConversationFixture(t, db, port, 4, nil)
	fg.RuntimeBinding = "launch"
	_, source := readySourceOn(t, s)
	setGrants(t, s, grantsapi.ToolListHandoffTargets, grantsapi.ToolAgentHandoff, "get_history")
	open := func(user, project, title string) string {
		t.Helper()
		if project == "" {
			p, err := s.projects.(*projects.Service).CreateProject(t.Context(), user, projectapi.ProjectInput{Name: title, RequestID: uuid.NewString()})
			if err != nil {
				t.Fatal(err)
			}
			project = p.ID
		}
		v, err := s.Create(t.Context(), user, conversationopsapi.CreateInput{ProjectID: project, RequestID: uuid.NewString(), AgentName: "agentA", Title: title})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "running target", func() bool {
			row, err := s.Load(v.ID)
			return err == nil && row.Status == sessionstate.Running
		})
		return v.ID
	}
	ids := []string{open("alice", source.ProjectID, "Twin"), open("alice", source.ProjectID, "Twin")}
	slices.Sort(ids)
	open("alice", "", "Private project")
	open("bob", "", "Private owner")

	access := BindingLookup{ChatBinding: s.ChatBinding, Residents: s.residentRecords, Agents: s.agents, CheckMembership: s.authorize}.PlatformAccess(db, fg.Client())
	host := mcp.NewTransport()
	inputs := host.ToolInputs()
	inputs.AgentLoop.ListHandoffTargets = s.ListHandoffTargets
	if err := host.InstallTools(inputs); err != nil {
		t.Fatal(err)
	}
	if err := host.BindPlatform(access.BindCall); err != nil {
		t.Fatal(err)
	}
	s.requireTool = host.RequireTool
	token, end := targetGrant(t, s, access, source.ID, false)
	request := func(id, body string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(mcp.RunnerContext(t.Context()), http.MethodPost, "/mcp/sessions/"+id, strings.NewReader(body))
		host.ServeSessionHTTP(w, req, id, token)
		got := w.Body.String()
		if w.Code != status || strings.Contains(got, "Private") {
			t.Fatalf("unexpected response %d: %s", w.Code, got)
		}
		return got
	}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	const call = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_handoff_targets","arguments":{}}}`
	if out := request(source.ID, list, 200); !strings.Contains(out, grantsapi.ToolListHandoffTargets) || strings.Contains(out, grantsapi.ToolAgentHandoff) {
		t.Fatal(out)
	}
	out := request(source.ID, call, 200)
	for _, id := range ids {
		if strings.Count(out, id) != 1 {
			t.Fatalf("expected each stable ID once: %s", out)
		}
	}
	request(ids[0], call, 401)
	setGrants(t, s, grantsapi.ToolAgentHandoff)
	if strings.Contains(request(source.ID, list, 200), grantsapi.ToolListHandoffTargets) || !strings.Contains(request(source.ID, call, 200), `"isError":true`) {
		t.Fatal("revoked grant available")
	}
	end()
	request(source.ID, list, 401)

	// Even after the owner restores the grant, a new drawer turn cannot
	// list or call discovery using the same session and agent.
	setGrants(t, s, grantsapi.ToolListHandoffTargets, grantsapi.ToolAgentHandoff, "get_history")
	token, end = targetGrant(t, s, access, source.ID, true)
	defer end()
	if strings.Contains(request(source.ID, list, 200), grantsapi.ToolListHandoffTargets) || !strings.Contains(request(source.ID, call, 200), `"isError":true`) {
		t.Fatal("embedded grant available")
	}
}

func targetGrant(t *testing.T, s *Service, access *turnqueue.PlatformAccess, id string, embedded bool) (string, func()) {
	t.Helper()
	turn := turnqueue.PlatformTurn{SessionID: id, TurnID: uuid.NewString(), WorkerGeneration: "worker", Claim: uuid.NewString()}
	q := conversationTurn{ID: turn.TurnID, Claim: turn.Claim, WorkerGeneration: turn.WorkerGeneration, Embedded: embedded}
	configured := &grantsapi.AgentCapabilities{Tools: []string{grantsapi.ToolListHandoffTargets, grantsapi.ToolAgentHandoff, "get_history"}}
	caps := dispatchCapabilities(&q, configured)
	if q.HandoffDiscovery == embedded || !configured.HasTool(grantsapi.ToolListHandoffTargets) || !configured.HasTool(grantsapi.ToolAgentHandoff) ||
		caps.HasTool(grantsapi.ToolAgentHandoff) == embedded || !caps.HasTool("get_history") {
		t.Fatal("dispatch scope and persisted grant disagree")
	}
	payload, err := json.Marshal(q.Dispatched())
	if err != nil {
		t.Fatal(err)
	}
	writer := turnqueue.NewPendingStore(s.db).Fenced()
	if err := writer.Save(id, []turnqueue.PendingTurn{{ID: turn.TurnID, Started: true, Payload: payload}}); err != nil {
		t.Fatal(err)
	}
	turn.Epoch, err = writer.ActiveEpoch(t.Context(), id, turn.TurnID, turn.Claim)
	if err != nil {
		t.Fatal(err)
	}
	token, err := access.Issue(t.Context(), turn, caps.Tools)
	if err != nil {
		t.Fatal(err)
	}
	return token.ForRunner(), func() {
		if err := writer.Save(id, nil); err != nil {
			t.Fatal(err)
		}
	}
}
