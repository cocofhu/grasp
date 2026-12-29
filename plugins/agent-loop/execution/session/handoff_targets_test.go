package session

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	turnqueue "github.com/cocofhu/grasp/plugins/conversation/queue"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
)

func TestHandoffTargetsPlatformPostgres(t *testing.T) {
	db := streamDB(t)
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	s, _, fg, _, _ := openConversationFixture(t, db, port, 4, nil)
	fg.RuntimeBinding = "launch"
	_, source := readySourceOn(t, s)
	setGrants(t, s, grantsapi.ToolListSessions, grantsapi.ToolSendMessage, "get_history")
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
	inputs.AgentLoop.ListSessions = s.ListSessionsTool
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
	const call = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_sessions","arguments":{}}}`
	if out := request(source.ID, list, 200); !strings.Contains(out, grantsapi.ToolListSessions) || strings.Contains(out, grantsapi.ToolSendMessage) {
		t.Fatal(out)
	}
	out := request(source.ID, call, 200)
	for _, id := range ids {
		if strings.Count(out, id) != 1 {
			t.Fatalf("expected each stable ID once: %s", out)
		}
	}
	for _, args := range []string{`{"query":"Twin"}`, `{"after":"cursor"}`, `{"limit":1}`} {
		got := request(source.ID, strings.Replace(call, "{}", args, 1), 200)
		if !strings.Contains(got, `"isError":true`) || !strings.Contains(got, badSessionInput) || strings.Contains(got, "Twin") {
			t.Fatalf("legacy list arguments %s: %s", args, got)
		}
	}
	request(ids[0], call, 401)
	setGrants(t, s, grantsapi.ToolSendMessage)
	if strings.Contains(request(source.ID, list, 200), grantsapi.ToolListSessions) || !strings.Contains(request(source.ID, call, 200), `"isError":true`) {
		t.Fatal("revoked grant available")
	}
	end()
	request(source.ID, list, 401)

	// Even after the owner restores the grant, a new drawer turn cannot
	// list or call discovery using the same session and agent.
	setGrants(t, s, grantsapi.ToolListSessions, grantsapi.ToolSendMessage, "get_history")
	token, end = targetGrant(t, s, access, source.ID, true)
	defer end()
	if strings.Contains(request(source.ID, list, 200), grantsapi.ToolListSessions) || !strings.Contains(request(source.ID, call, 200), `"isError":true`) {
		t.Fatal("embedded grant available")
	}
}

func targetGrant(t *testing.T, s *Service, access *turnqueue.PlatformAccess, id string, embedded bool) (string, func()) {
	t.Helper()
	turn := turnqueue.PlatformTurn{SessionID: id, TurnID: uuid.NewString(), WorkerGeneration: "worker", Claim: uuid.NewString()}
	q := conversationTurn{ID: turn.TurnID, Claim: turn.Claim, WorkerGeneration: turn.WorkerGeneration, Embedded: embedded}
	configured, _ := s.agents.Get("agentA")
	configuredCaps := configured.Capabilities
	caps := dispatchCapabilities(&q, configuredCaps)
	if q.HandoffDiscovery != (!embedded && configuredCaps.HasSessionTools()) || embedded && caps.HasSessionTools() {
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
