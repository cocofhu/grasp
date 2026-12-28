package session

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	conversationopsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent-loop/execution/handoff"
	grantsapi "github.com/cocofhu/grasp/plugins/agent/api/grants"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	conversationapi "github.com/cocofhu/grasp/plugins/conversation/records/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	projectscodes "github.com/cocofhu/grasp/plugins/projects/api/errcodes"
	projects "github.com/cocofhu/grasp/plugins/projects/workspaces"
	projectapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api"
	workspaceapi "github.com/cocofhu/grasp/plugins/projects/workspaces/api/workspace"
)

func readySource(t *testing.T) (*Service, *conversationapi.Session) {
	t.Helper()
	acp, port := fakeACPServer(t)
	t.Cleanup(acp.Close)
	return readySourceAt(t, port)
}

func readySourceAt(t *testing.T, port int) (*Service, *conversationapi.Session) {
	t.Helper()
	s, _, _, _ := newConversationFixture(t, port, 1)
	return readySourceOn(t, s)
}

func readySourceOn(t *testing.T, s *Service) (*Service, *conversationapi.Session) {
	t.Helper()
	// The database status changes before the startup hook finishes publishing.
	// Wait for its last query before tests install fault injection callbacks.
	started := make(chan struct{})
	ready := sync.OnceFunc(func() { close(started) })
	s.sbx.SetConversationSandboxRecoveredHook(func(id uint) {
		s.onSandboxRecovered(id)
		ready()
	})
	v, err := s.Create(t.Context(), "alice", conversationopsapi.CreateInput{ProjectID: testProject(t, s, nil), RequestID: uuid.NewString(), AgentName: "agentA"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "project recovery hook", func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	s.sbx.SetConversationSandboxRecoveredHook(s.onSandboxRecovered)
	waitFor(t, "initial project", func() bool {
		r, err := s.Load(v.ID)
		return err == nil && r.Status != sessionstate.Starting
	})
	r, err := s.Load(v.ID)
	if err != nil || r.Status != sessionstate.Running {
		t.Fatalf("open: %v %s", err, r.Error)
	}
	return s, r
}

func TestConcurrentConversationsShareOneProject(t *testing.T) {
	acp, port := fakeACPServer(t)
	defer acp.Close()
	s, _, _, db := newConversationFixture(t, port, 1)
	var wg sync.WaitGroup
	projectID := testProject(t, s, nil)
	ids := make([]string, 8)
	for i := range ids {
		wg.Go(func() {
			v, err := s.Create(t.Context(), "alice", conversationopsapi.CreateInput{ProjectID: projectID, RequestID: []string{"x", "y"}[i%2], AgentName: "agentA"})
			if err != nil {
				t.Error(err)
				return
			}
			ids[i] = v.ID
		})
	}
	wg.Wait()
	for i, id := range ids {
		if id == "" || id != ids[i%2] {
			t.Fatal("non-idempotent open")
		}
	}
	a, b := counts(t, db)
	if a != 2 || b != 1 {
		t.Fatalf("sessions=%d sandboxes=%d", a, b)
	}
	waitFor(t, "both ready", func() bool {
		a, _ := s.Load(ids[0])
		b, _ := s.Load(ids[1])
		return a != nil && b != nil && a.Status == sessionstate.Running && b.Status == sessionstate.Running
	})
}

func setGrants(t *testing.T, s *Service, grants ...string) {
	t.Helper()
	a, _ := s.agents.Get("agentA")
	a.Capabilities = &grantsapi.AgentCapabilities{Tools: grants}
	if err := conversationFixtureAgentCatalog(s).Save(a); err != nil {
		t.Fatal(err)
	}
}

type partialSpace struct {
	projectapi.Service
	ready   bool
	repos   []projectapi.Repo
	calls   map[string]projectapi.SpaceInput
	created func()
}

func (f *partialSpace) CreateSpace(_ context.Context, _, _ string, in projectapi.SpaceInput) (projectapi.Space, error) {
	f.calls[in.RequestID] = in
	if f.created != nil {
		f.created()
	}
	return projectapi.Space{ID: "child", Ready: f.ready, Repos: f.repos}, nil
}
func (f *partialSpace) Resolve(ctx context.Context, user, project, space string) (projectapi.Location, error) {
	if space == "child" {
		return projectapi.Location{ProjectID: project, ProjectOwner: user, SpaceID: space, Ready: f.ready, Dir: ".grasp-spaces/child"}, nil
	}
	return f.Service.Resolve(ctx, user, project, space)
}

// Existing recovery tests seed an atomic first turn so that they can
// interrupt the publisher at each commit boundary. This fixture is never
// installed on the MCP transport.
func (s *Service) firstTurnFixture(ctx context.Context, call toolapi.Invocation) (string, bool) {
	out, err := s.handoff().Execute(ctx, call.SessionID, call.Token, call.Arguments)
	if err != nil {
		return err.Error(), true
	}
	return out, false
}

func (s *Service) handoff() handoff.Executor {
	return handoff.Executor{
		Records: s, Projects: s.projects, Existing: s.existingSession, Reserve: s.reserveSession,
		Append: s.appendHandoff, Notify: s.workspaceChanged, ValidateTarget: s.validateHandoffTarget,
		Source: func(ctx context.Context, id, token string, required ...grantsapi.WorkspaceToolKind) (*conversationapi.Session, error) {
			row, err := s.LoadContext(ctx, id)
			if err != nil || token != fixtureBearer(row.ChatID) || row.Status != sessionstate.Running || row.WorkspaceDeleted {
				return nil, errHandoffTarget
			}
			a, ok := s.agents.Get(row.AgentName)
			if !ok || !a.Capabilities.HasTool(grantsapi.ToolSendMessage) || len(required) > 1 && !a.Capabilities.HasTool(grantsapi.ToolCreateSession) {
				return nil, errHandoffTarget
			}
			return row, nil
		},
	}
}
func runWorkspaceTool(t *testing.T, call toolapi.Handler, source *conversationapi.Session, args map[string]any) handoff.Result {
	t.Helper()
	out, failed := call(t.Context(), toolapi.Invocation{SessionID: source.ID, Token: fixtureBearer(source.ChatID), Arguments: args})
	if failed {
		t.Fatal(out)
	}
	var result handoff.Result
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	if result.SpaceID == "" || strings.Contains(out, "prompt") || strings.Contains(out, "reply") || strings.Contains(out, "token") {
		t.Fatalf("unexpected tool response %q", out)
	}
	return result
}

func TestHandoffStartsOrdinaryCancellableTurnWithOnlyExplicitPrompt(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	receiver, _ := s.agents.Get("agentA")
	receiver.Name, receiver.Capabilities = "reviewer", nil
	if err := conversationFixtureAgentCatalog(s).Save(receiver); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.Messages(source.ID, source.UserID); err != nil || len(rows) != 0 || s.ActiveCount() != 0 {
		t.Fatal("manual creation must open an empty session")
	}
	s.SetChatterForTest(newRestoreChat(false))
	if _, err := s.QueueTurn(source.ID, source.UserID, conversationopsapi.TurnInput{ClientMessageID: uuid.NewString(), Text: "private source history"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "source done", s.findQueue(source.ID).Idle)
	gate := newGateChat(true)
	defer gate.release()
	s.SetChatterForTest(gate)
	events, unsubscribe, err := s.Subscribe(source.ID, source.UserID, -1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	<-events
	const prompt = "  Inspect @notes and report the issue.\n"
	args := map[string]any{"agentName": "reviewer", "prompt": prompt}
	out := runWorkspaceTool(t, s.firstTurnFixture, source, args)
	if !out.Ready || out.SpaceID != source.SpaceID || out.TargetSessionID == "" {
		t.Fatalf("no handoff: %+v", out)
	}
	select {
	case event := <-events:
		if event.Event != string(ConversationEventWorkspaceChanged) || len(event.Payload) != 0 {
			t.Fatalf("unexpected workspace event: %+v", event)
		}
	default:
		t.Fatal("missing refresh notification")
	}
	waitFor(t, "new agent executing", gate.started)
	if len(gate.snapshot()) != 1 || gate.snapshot()[0] != prompt {
		t.Fatalf("unexpected prompt %#v", gate.snapshot())
	}
	target, err := s.Require(out.TargetSessionID, source.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if target.AgentName != "reviewer" || target.SourceSessionID != source.ID || target.ChatID == "" || target.ChatID == source.ChatID ||
		target.SandboxID != source.SandboxID || target.SpaceID != source.SpaceID {
		t.Fatal("incorrect target, isolation or location")
	}
	if _, err := s.handoff().Execute(t.Context(), target.ID, fixtureBearer(target.ChatID), args); err == nil {
		t.Fatal("target inherited the source tool grants")
	}
	if _, err := s.Require(out.TargetSessionID, "bob"); err == nil {
		t.Fatal("foreign target access")
	}
	if _, err := s.Close(t.Context(), source.ID, source.UserID); err != nil {
		t.Fatal(err)
	}
	if s.findQueue(target.ID).Idle() {
		t.Fatal("closing the parent stopped the target")
	}
	if err := cancelFixtureTurn(t, s, target.ID, target.UserID, fixtureTurnID(t, s, target.ID)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "normal user cancellation", s.findQueue(target.ID).Idle)
	if rows, err := s.Messages(target.ID, target.UserID); err != nil || len(rows) == 0 || rows[0].Content != prompt || len(rows[0].References)+len(rows[0].Images)+len(rows[0].Annotations) != 0 {
		t.Fatalf("wrong first message: %+v, %v", rows, err)
	}
	if rows, err := s.Messages(source.ID, source.UserID); err != nil || len(rows) != 2 {
		t.Fatalf("target sent back to source: %d, %v", len(rows), err)
	}
}

func TestHandoffConcurrentAndRestartReplay(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	gate := newRestoreChat(false)
	s.SetChatterForTest(gate)
	args := map[string]any{"agentName": source.AgentName, "prompt": "review"}
	var wg sync.WaitGroup
	results := make([]string, 8)
	for i := range results {
		wg.Go(func() {
			out, err := s.handoff().Execute(t.Context(), source.ID, fixtureBearer(source.ChatID), args)
			if err != nil {
				t.Error(err)
				return
			}
			results[i] = out
		})
	}
	wg.Wait()
	for _, result := range results {
		if result == "" || result != results[0] {
			t.Fatalf("non-idempotent dispatch: %+v", results)
		}
	}
	result := runWorkspaceTool(t, s.firstTurnFixture, source, args)
	waitFor(t, "first handoff settled", s.findQueue(result.TargetSessionID).Idle)
	restarted := New(s.db, s.sbx, s.agents, s.repositories)
	restarted.SetProjects(s.projects, s.env)
	restarted.SetChatterForTest(gate)
	restarted.RestoreQueuedTurns()
	if replay := runWorkspaceTool(t, restarted.firstTurnFixture, source, args); replay != result {
		t.Fatal("restart lost target")
	}
	if len(gate.seen()) != 1 || restarted.ActiveCount() != 0 {
		t.Fatalf("unexpected execution count %d", len(gate.seen()))
	}
	if n, guests := counts(t, s.db); n != 2 || guests != 1 {
		t.Fatalf("sessions=%d guests=%d", n, guests)
	}
	if rows, err := restarted.Messages(result.TargetSessionID, source.UserID); err != nil || len(rows) != 2 {
		t.Fatalf("transcript: %v, %v", rows, err)
	}
	if rows, err := restarted.Messages(source.ID, source.UserID); err != nil || len(rows) != 0 {
		t.Fatal("the receiver's reply reached the source")
	}
	if _, err := restarted.Close(t.Context(), result.TargetSessionID, source.UserID); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Delete(t.Context(), result.TargetSessionID, source.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.handoff().Execute(t.Context(), source.ID, fixtureBearer(source.ChatID), args); err == nil {
		t.Fatal("recreated deleted conversation")
	}
}

func TestHandoffRollsBackCreationOnAdmissionFailure(t *testing.T) {
	gate := newGateChat(false)
	fail := true
	s, db, id := newConversationForQueueEdit(t, gate, func() bool { prev := fail; fail = false; return prev })
	source, err := s.Require(id, "alice")
	if err != nil {
		t.Fatal(err)
	}
	setGrants(t, s, "send_message")
	args := map[string]any{"requestId": "stable", "agentName": source.AgentName, "prompt": "review"}
	if _, err := s.handoff().Execute(t.Context(), id, fixtureBearer(source.ChatID), args); err == nil {
		t.Fatal("admission fault ignored")
	}
	if n, _ := counts(t, db); n != 1 || gate.count() != 0 {
		t.Fatalf("failed admission published a target: sessions=%d turns=%d", n, gate.count())
	}
	result := runWorkspaceTool(t, s.firstTurnFixture, source, args)
	waitFor(t, "resumed first turn", s.findQueue(result.TargetSessionID).Idle)
	args["prompt"] = "changed"
	if _, err := s.handoff().Execute(t.Context(), id, fixtureBearer(source.ChatID), args); err == nil {
		t.Fatal("changed payload reused the reserved session")
	}
	if n, _ := counts(t, db); n != 2 || gate.count() != 1 {
		t.Fatalf("sessions=%d turns=%d", n, gate.count())
	}
}

func TestInlineWorkspaceHandoffNeedsReadyCheckoutAndLiveGrants(t *testing.T) {
	s, source := readySource(t)
	gate := newGateChat(false)
	s.SetChatterForTest(gate)
	f := &partialSpace{Service: s.projects, calls: map[string]projectapi.SpaceInput{}}
	s.projects = f
	setGrants(t, s, "send_message", "create_session")
	args := map[string]any{"agentName": source.AgentName, "prompt": "review", "requestId": "combined", "workspaceMode": "isolated"}
	blocked := runWorkspaceTool(t, s.firstTurnFixture, source, args)
	if blocked.Ready || blocked.SpaceID != "child" || blocked.TargetSessionID != "" {
		t.Fatalf("premature admission %+v", blocked)
	}
	f.ready = true
	f.created = func() { setGrants(t, s, "send_message") }
	if _, err := s.handoff().Execute(t.Context(), source.ID, fixtureBearer(source.ChatID), args); err == nil {
		t.Fatal("ignored grant revoked during checkout")
	}
	if n, _ := counts(t, s.db); n != 1 || gate.count() != 0 {
		t.Fatal("started a partial or unauthorized task")
	}
	f.created = nil
	setGrants(t, s, "send_message", "create_session")
	got := runWorkspaceTool(t, s.firstTurnFixture, source, args)
	if got.TargetSessionID == "" || !got.Ready || got.SpaceID != blocked.SpaceID {
		t.Fatalf("missing admission %+v", got)
	}
	if again := runWorkspaceTool(t, s.firstTurnFixture, source, args); again != got {
		t.Fatal("retry returned another session")
	}
	waitFor(t, "combined handoff settled", s.findQueue(got.TargetSessionID).Idle)
	if n, _ := counts(t, s.db); n != 2 || gate.count() != 1 || len(f.calls) != 1 {
		t.Fatalf("sessions=%d turns=%d workspaces=%d", n, gate.count(), len(f.calls))
	}
	for _, in := range f.calls {
		if in.SourceSpaceID != source.SpaceID || in.Repos != nil {
			t.Fatal("incorrect repository inheritance")
		}
	}
}

func (f *partialSpace) LockSession(context.Context, string, projectapi.Location) error {
	return nil
}

func TestHandoffIndependentControllersShareOneAdmission(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	gate := newGateChat(true)
	defer gate.release()
	s.SetChatterForTest(gate)
	peer := New(s.db, s.sbx, s.agents, s.repositories)
	peer.SetProjects(s.projects, s.env)
	peer.SetChatterForTest(gate)
	peer.RestoreQueuedTurns()

	var wg sync.WaitGroup
	var responses [2]string
	start := make(chan struct{})
	args := map[string]any{"requestId": "same", "agentName": source.AgentName, "prompt": "review"}
	for index, service := range []*Service{s, peer} {
		wg.Go(func() {
			<-start
			out, err := service.handoff().Execute(t.Context(), source.ID, fixtureBearer(source.ChatID), args)
			if err != nil {
				t.Error(err)
			}
			responses[index] = out
		})
	}
	close(start)
	wg.Wait()
	if responses[0] == "" || responses[0] != responses[1] {
		t.Fatalf("two controllers disagreed: %v", responses)
	}
	waitFor(t, "one receiving worker", gate.started)
	if n, _ := counts(t, s.db); n != 2 || gate.count() != 1 || s.ActiveCount()+peer.ActiveCount() != 1 {
		t.Fatal("controllers started duplicate targets or turns")
	}
	gate.release()
	waitFor(t, "both controllers idle", func() bool { return s.ActiveCount()+peer.ActiveCount() == 0 })
}

func TestDirectHandoffWinsBeforeWorkspaceReservation(t *testing.T) {
	for _, offline := range []bool{false, true} {
		name := "online"
		if offline {
			name = "offline"
		}
		t.Run(name, func(t *testing.T) {
			s, src := readySource(t)
			setGrants(t, s, "send_message", "create_session")
			gate := newGateChat(false)
			defer gate.release()
			s.SetChatterForTest(gate)
			var prepared atomic.Int32
			t.Cleanup(s.sbx.(*conversationFixtureResident).commands.Set(func(_ context.Context, command string, input io.Reader) ([]byte, error) {
				prepared.Add(1)
				return []byte(`{"result":{}}`), nil
			}))
			peer := New(s.db, s.sbx, s.agents, s.repositories)
			peer.SetProjects(s.projects, s.env)
			peer.SetChatterForTest(gate)
			peer.RestoreQueuedTurns()
			tool := peer.handoff()
			if offline {
				unavailable := projects.New(s.db, nil, nil, nil)
				t.Cleanup(unavailable.Stop)
				tool.Projects = unavailable
			}
			lookup := tool.Existing
			tool.Existing = func(ctx context.Context, key, user, source, digest string) (*conversationapi.Session, error) {
				seen, err := lookup(ctx, key, user, source, digest)
				if err != nil || seen != nil {
					t.Fatal(err, seen)
				}
				// Let a second controller complete a conflicting request after the first lookup.
				direct := runWorkspaceTool(t, s.firstTurnFixture, src, map[string]any{"requestId": "same", "agentName": src.AgentName, "prompt": "Review here"})
				waitFor(t, "direct delivered", s.findQueue(direct.TargetSessionID).Idle)
				return seen, err
			}
			args := map[string]any{"requestId": "same", "agentName": src.AgentName, "prompt": "Review in child", "workspaceMode": "isolated"}
			result, err := tool.Execute(t.Context(), src.ID, fixtureBearer(src.ChatID), args)
			list, e := s.projects.List(t.Context(), src.UserID)
			if e != nil || len(list) != 1 {
				t.Fatalf("list projects: %v, count %d", e, len(list))
			}
			n, _ := counts(t, s.db)
			t.Logf("caller A returned %q, err=%v; sessions=%d dispatched=%d spaces=%d prepareCalls=%d", result, err, n, gate.count(), len(list[0].Spaces), prepared.Load())
			if failure, ok := errors.AsType[*apperr.Error](err); !ok || failure.Code != apperr.RequestConflict || n != 2 || gate.count() != 1 || len(list[0].Spaces) != 1 || prepared.Load() != 0 {
				t.Fatal("the losing request created a child workspace")
			}
		})
	}
}

func TestWorkspaceModeChain(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message", "create_session")
	s.SetChatterForTest(newRestoreChat(false))
	// Exercise real project, claim and session persistence. The gateway
	// fixtures have no guest, so acknowledge the directory-only checkouts.
	defer s.sbx.(*conversationFixtureResident).commands.Set(func(_ context.Context, _ string, _ io.Reader) ([]byte, error) {
		return []byte(`{"result":{}}`), nil
	})()
	wait := func(id string) *conversationapi.Session {
		t.Helper()
		var row *conversationapi.Session
		waitFor(t, "session running", func() bool {
			var err error
			row, err = s.Load(id)
			q := s.findQueue(id)
			return err == nil && row.Status == sessionstate.Running && (q == nil || q.Idle())
		})
		return row
	}
	isolate := map[string]any{"agentName": "agentA", "requestId": "review", "prompt": "Review", "workspaceMode": "isolated"}
	b := runWorkspaceTool(t, s.firstTurnFixture, source, isolate)
	if !b.Ready || b.TaskID == "" || b.TaskID != source.TaskID || b.SpaceID == source.SpaceID || b.WorkspaceKind != workspaceapi.WorkspaceIsolated {
		t.Fatal(b)
	}
	reviewer := wait(b.TargetSessionID)
	if again := runWorkspaceTool(t, s.firstTurnFixture, source, isolate); again != b {
		t.Fatal(again, b)
	}
	qa := runWorkspaceTool(t, s.firstTurnFixture, reviewer, map[string]any{"agentName": "agentA", "prompt": "QA"})
	qaSession := wait(qa.TargetSessionID)
	if qa.SpaceID != b.SpaceID || qa.WorkspaceKind != b.WorkspaceKind || qaSession.WorkDir != reviewer.WorkDir || qaSession.SandboxID != source.SandboxID {
		t.Fatal(qa, b)
	}
	c := runWorkspaceTool(t, s.firstTurnFixture, reviewer, isolate)
	next := wait(c.TargetSessionID)
	if next.SpaceID == reviewer.SpaceID || next.SpaceID == source.SpaceID || next.TaskID != source.TaskID || next.WorkspaceKind != workspaceapi.WorkspaceIsolated {
		t.Fatal(c)
	}
	for _, row := range []*conversationapi.Session{qaSession, reviewer} {
		if _, err := s.Close(t.Context(), row.ID, row.UserID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Restart(t.Context(), reviewer.ID, reviewer.UserID); err != nil {
		t.Fatal(err)
	}
	if reopened := wait(reviewer.ID); reopened.WorkDir != reviewer.WorkDir || reopened.SpaceID != reviewer.SpaceID {
		t.Fatal("lost workspace on reopen")
	}
	manual := conversationopsapi.CreateInput{ProjectID: source.ProjectID, SpaceID: source.SpaceID, AgentName: source.AgentName, RequestID: "manual", WorkspaceMode: workspaceapi.WorkspaceIsolate}
	first, err := s.Create(t.Context(), source.UserID, manual)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Create(t.Context(), source.UserID, manual)
	if err != nil || first.ID != again.ID {
		t.Fatal("duplicate manual creation", err)
	}
	created := wait(first.ID)
	if created.TaskID != source.TaskID || created.WorkspaceKind != workspaceapi.WorkspaceIsolated || created.SpaceID == source.SpaceID {
		t.Fatal("manual mode lost")
	}
	manual.SpaceID, manual.RequestID, manual.WorkspaceMode = b.SpaceID, "join", workspaceapi.WorkspaceInherit
	if _, err := s.Create(t.Context(), source.UserID, manual); err == nil {
		t.Fatal("joined isolated target without a parent or handoff")
	}
	checkSideWorkspace(t, s, reviewer, source, manual)
}

func checkSideWorkspace(t *testing.T, s *Service, parent, other *conversationapi.Session, in conversationopsapi.CreateInput) {
	t.Helper()
	in.ParentSessionID = other.ID
	if _, err := s.Create(t.Context(), parent.UserID, in); err == nil {
		t.Fatal("joined a different workspace from the parent")
	}
	in.ParentSessionID = "missing"
	if _, err := s.Create(t.Context(), parent.UserID, in); err == nil {
		t.Fatal("accepted an unknown parent")
	}
	in.ParentSessionID, in.WorkspaceMode = parent.ID, workspaceapi.WorkspaceIsolate
	if _, err := s.Create(t.Context(), parent.UserID, in); err == nil {
		t.Fatal("side chat unexpectedly copied a workspace")
	}
	in.WorkspaceMode = workspaceapi.WorkspaceInherit
	row, err := s.Create(t.Context(), parent.UserID, in)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.Load(row.ID)
	if err != nil || saved.SpaceID != parent.SpaceID || saved.WorkDir != parent.WorkDir ||
		saved.SandboxID != parent.SandboxID || saved.SourceSessionID != parent.ID || saved.ID == parent.ID {
		t.Fatal("side chat did not get its own conversation in the parent's checkout", err)
	}
	if retry, err := s.Create(t.Context(), parent.UserID, in); err != nil || retry.ID != row.ID {
		t.Fatal("retry created a second side chat", err)
	}
	in.ParentSessionID = other.ID
	if _, err := s.Create(t.Context(), parent.UserID, in); err == nil {
		t.Fatal("retry with a different parent was accepted")
	}
}

func TestNestedRepositoryBlocksSessionAndHandoff(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message", "create_session")
	const path = "web/sample"
	s.projects = &partialSpace{Service: s.projects, calls: map[string]projectapi.SpaceInput{},
		repos: []projectapi.Repo{{Error: projectapi.NestedRepository, ErrorPath: path}}}
	manual := conversationopsapi.CreateInput{ProjectID: source.ProjectID, SpaceID: source.SpaceID,
		AgentName: source.AgentName, RequestID: "copy", WorkspaceMode: workspaceapi.WorkspaceIsolate}
	_, err := s.Create(t.Context(), source.UserID, manual)
	if app, ok := errors.AsType[*apperr.Error](err); !ok || app.Code != projectscodes.WorkspaceNestedRepository || app.Params["path"] != path {
		t.Fatalf("missing snapshot error: %v", err)
	}
	result := runWorkspaceTool(t, s.firstTurnFixture, source, map[string]any{
		"agentName": source.AgentName, "prompt": "review", "workspaceMode": "isolated",
	})
	if n, _ := counts(t, s.db); n != 1 || result.Ready || result.TargetSessionID != "" || result.NestedRepository != path {
		t.Fatalf("expected an incomplete copy and no new session, got %d sessions and %+v", n, result)
	}
}

func TestHandoffDisconnectBeforeAndAfterAdmission(t *testing.T) {
	s, source := readySource(t)
	setGrants(t, s, "send_message")
	chat := newGateChat(true)
	defer chat.release()
	s.SetChatterForTest(chat)
	args := map[string]any{"requestId": "stable", "agentName": source.AgentName, "prompt": "review"}
	executor := s.handoff()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := executor.Execute(ctx, source.ID, fixtureBearer(source.ChatID), args); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request returned %v", err)
	}
	if n, _ := counts(t, s.db); n != 1 || chat.count() != 0 {
		t.Fatal("cancelled request reached admission")
	}

	// Lose the response after the first turn is durable. Retrying the same
	// request must observe the original target and its single live turn.
	active, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	executor.Notify = func(string) { disconnect() }
	result, err := executor.Execute(active, source.ID, fixtureBearer(source.ChatID), args)
	if err != nil || active.Err() != context.Canceled {
		t.Fatalf("admission = %q, err = %v, request = %v", result, err, active.Err())
	}
	waitFor(t, "admitted handoff", chat.started)
	retry, err := s.handoff().Execute(t.Context(), source.ID, fixtureBearer(source.ChatID), args)
	if err != nil || result != retry {
		t.Fatalf("retry returned %q, %v after %q", retry, err, result)
	}
	if n, _ := counts(t, s.db); n != 2 || chat.count() != 1 {
		t.Fatalf("sessions = %d, executions = %d", n, chat.count())
	}
	chat.release()
	waitFor(t, "disconnected handoff completed", func() bool { return s.ActiveCount() == 0 })
}
