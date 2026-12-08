package runtime

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/prompts"

	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/mcp/mcptest"
	"github.com/cocofhu/grasp/internal/models"
)

// The TestRunAgent* / TestReact* cases below are the fake end-to-end suite: they
// drive the real acpProvider through an in-memory fakeBridge + fakeManager
// (no Docker, no Cursor API key) over the full RunAgent / React flow. CI's
// blocking `server:e2e:fake` job selects them by name via
// `go test -run 'TestRunAgent|TestReact'`, as the credential-free counterpart to
// the live `server:e2e` job (TestCursorLive*). Keep new fake-e2e cases under one
// of those two name prefixes so the job keeps picking them up.

// testOpts is a fast, Docker-free provider config: tiny backoff so retries
// don't slow the suite, short idle window for the stall test.
func testOpts() Options {
	return Options{
		SandboxMaxAttempts:  3,
		SandboxRetryBackoff: time.Millisecond,
		ChatIdleTimeout:     80 * time.Millisecond,
		NodeHardCap:         time.Minute,
	}
}

func setupProvider(t *testing.T, chatFor func(attempt int) chatFunc) (*acpProvider, *mcp.Host, *memStore, *fakeManager, *countingRegistry, NodeReq) {
	return setupProviderBackend(t, clicatalog.BackendCursor, chatFor)
}

func setupProviderBackend(t *testing.T, backend clicatalog.Backend, chatFor func(attempt int) chatFunc) (*acpProvider, *mcp.Host, *memStore, *fakeManager, *countingRegistry, NodeReq) {
	t.Helper()
	store := newMemStore()
	host := mcp.NewHost(store)
	runID, nodeID := "run-1", "node-1"
	tok := mcptest.Grant(host, runID)
	t.Cleanup(func() { mcptest.End(host, runID) })
	profiles := writeAgent(t, "test-agent", `{"acpBackend":"`+string(backend)+`","env":{"GRASP_CURSOR_API_KEY":"fake","GRASP_CLAUDE_API_KEY":"fake","GRASP_CODEBUDDY_API_KEY":"fake","GRASP_TRAE_API_KEY":"fake"}}`)
	mgr := newFakeManager(t, host, runID, nodeID, tok, chatFor)
	opts := testOpts()
	opts.ProfilesRoot = profiles
	p, reg := newTestProviderBackend(t, host, opts, mgr, backend)
	req := NodeReq{RunID: runID, NodeID: nodeID, NodeType: "agent", Caps: testPlainCaps, Token: tok,
		Config: map[string]any{"prompt": "do it", "produces": "report.md", "agent_profile": "test-agent"}, Vars: map[string]any{}}
	return p, host, store, mgr, reg, req
}

func TestRunAgentHappyPath(t *testing.T) {
	p, _, store, mgr, reg, req := setupProvider(t, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{narration: "done work", produces: map[string]string{"report.md": "# report\nok"}}
		}
	})
	res, err := p.RunAgent(context.Background(), req)
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if res.OutputMd == "" {
		t.Error("expected narration output")
	}
	if c, ok := store.Get("run-1", "report.md"); !ok || c == "" {
		t.Errorf("produces not stored: got %q ok=%v", c, ok)
	}
	if mgr.createCount() != 1 {
		t.Errorf("create count = %d, want 1", mgr.createCount())
	}
	if !reg.balanced() {
		t.Errorf("sandbox registry not balanced: %+v", reg)
	}
}

func TestRunAgentRetryThenSucceed(t *testing.T) {
	p, _, store, mgr, reg, req := setupProvider(t, func(attempt int) chatFunc {
		return func(int) turnAction {
			if attempt < 2 {
				return turnAction{dropConn: true} // ErrConnClosed -> retryable
			}
			return turnAction{narration: "recovered", produces: map[string]string{"report.md": "ok"}}
		}
	})
	res, err := p.RunAgent(context.Background(), req)
	if err != nil {
		t.Fatalf("RunAgent should recover after retries: %v", err)
	}
	if res.OutputMd == "" {
		t.Error("expected narration after recovery")
	}
	if _, ok := store.Get("run-1", "report.md"); !ok {
		t.Error("produces missing after recovery")
	}
	if mgr.createCount() != 3 {
		t.Errorf("create count = %d, want 3 (2 failed + 1 ok)", mgr.createCount())
	}
	if !reg.balanced() {
		t.Errorf("sandbox leaked across retries: %+v", reg)
	}
}

func TestRunAgentRetryExhausted(t *testing.T) {
	p, _, _, mgr, reg, req := setupProvider(t, func(int) chatFunc {
		return func(int) turnAction { return turnAction{dropConn: true} }
	})
	p.opts.SandboxMaxAttempts = 2
	_, err := p.RunAgent(context.Background(), req)
	if err == nil {
		t.Fatal("expected error after exhausting retries")
	}
	if !isRetryableSandboxErr(err) {
		t.Errorf("final error should still classify retryable, got %v", err)
	}
	if mgr.createCount() != 2 {
		t.Errorf("create count = %d, want 2 (== SandboxMaxAttempts)", mgr.createCount())
	}
	if !reg.balanced() {
		t.Errorf("sandbox leaked: %+v", reg)
	}
}

func TestRunAgentIdleTimeoutRetries(t *testing.T) {
	p, _, store, mgr, _, req := setupProvider(t, func(attempt int) chatFunc {
		return func(int) turnAction {
			if attempt == 0 {
				return turnAction{stall: true} // no events -> ErrChatIdle -> retryable
			}
			return turnAction{narration: "second try", produces: map[string]string{"report.md": "ok"}}
		}
	})
	p.opts.SandboxMaxAttempts = 2
	res, err := p.RunAgent(context.Background(), req)
	if err != nil {
		t.Fatalf("idle timeout should retry and succeed: %v", err)
	}
	if res.OutputMd == "" {
		t.Error("expected narration on the retry")
	}
	if _, ok := store.Get("run-1", "report.md"); !ok {
		t.Error("produces missing after idle retry")
	}
	if mgr.createCount() != 2 {
		t.Errorf("create count = %d, want 2", mgr.createCount())
	}
}

func TestRunAgentNonRetryableError(t *testing.T) {
	p, _, _, mgr, _, req := setupProvider(t, func(int) chatFunc {
		return func(int) turnAction { return turnAction{sendError: "model refused"} }
	})
	_, err := p.RunAgent(context.Background(), req)
	if err == nil {
		t.Fatal("expected an error from the agent-reported failure")
	}
	if isRetryableSandboxErr(err) {
		t.Errorf("agent error must not be retryable: %v", err)
	}
	if mgr.createCount() != 1 {
		t.Errorf("create count = %d, want 1 (no retry on agent error)", mgr.createCount())
	}
}

// reactChat scripts a react sandbox: turn 0 (open or prime) and later turns.
func reactSetup(t *testing.T, chatFor func(attempt int) chatFunc) (*acpProvider, *mcp.Host, *memStore, *fakeManager, NodeReq) {
	return reactSetupBackend(t, clicatalog.BackendCursor, chatFor)
}

func reactSetupBackend(t *testing.T, backend clicatalog.Backend, chatFor func(attempt int) chatFunc) (*acpProvider, *mcp.Host, *memStore, *fakeManager, NodeReq) {
	store := newMemStore()
	host := mcp.NewHost(store)
	runID, nodeID := "run-r", "node-r"
	tok := mcptest.Grant(host, runID)
	t.Cleanup(func() { mcptest.End(host, runID) })
	profiles := writeAgent(t, "react-agent", `{"acpBackend":"`+string(backend)+`","env":{"GRASP_CURSOR_API_KEY":"fake","GRASP_CLAUDE_API_KEY":"fake","GRASP_CODEBUDDY_API_KEY":"fake","GRASP_TRAE_API_KEY":"fake"}}`)
	mgr := newFakeManager(t, host, runID, nodeID, tok, chatFor)
	opts := testOpts()
	opts.ProfilesRoot = profiles
	p, _ := newTestProviderBackend(t, host, opts, mgr, backend)
	req := NodeReq{RunID: runID, NodeID: nodeID, NodeType: "agent", Caps: testClarifyCaps, Token: tok,
		Config: map[string]any{"prompt": "clarify", "max_rounds": 3, "agent_profile": "react-agent"}, Vars: map[string]any{}}
	return p, host, store, mgr, req
}

// clarifyFirstTurn parks the session and sends the user's first message —
// the opening LLM turn of a clarify Agent.
func clarifyFirstTurn(p *acpProvider, req NodeReq) ReactTurn {
	if open := p.ReactOpen(context.Background(), req); open.SetupErr != nil {
		return open
	}
	first := []models.ReactMessage{{Role: "human", Text: "start"}}
	return p.ReactReply(context.Background(), req, first, "start", nil, false)
}

func clarified() map[string]string {
	return map[string]string{mcp.ClarifiedRequirementArtifactName: mcp.MinimalValidClarifiedRequirementJSON}
}

func TestReactOpenPausesThenReplyFinishes(t *testing.T) {
	p, _, store, _, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 { // opening turn raises a question
				return turnAction{narration: "need info", questions: []models.ReactQuestion{{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}}}
			}
			return turnAction{narration: "clarified", produces: clarified()}
		}
	})
	open := clarifyFirstTurn(p, req)
	if open.Done {
		t.Fatal("opening turn with a question should pause, not finish")
	}
	if len(open.Questions) == 0 {
		t.Fatal("expected questions on the opening turn")
	}
	hist := []models.ReactMessage{{Role: "agent", Text: "need info"}, {Role: "human", Text: "answer"}}
	reply := p.ReactReply(context.Background(), req, hist, "answer", nil, true)
	if !reply.Done {
		t.Fatalf("reply should finish the clarification, got %+v", reply)
	}
	if _, ok := store.Get("run-r", mcp.ClarifiedRequirementArtifactName); !ok {
		t.Error("clarified requirement not written on finish")
	}
}

const poisonedResumeError = "exit status 1; stderr: NonRetriableError: Provider Error We're having trouble connecting to the model provider. This might be temporary - please try again in a moment."

func TestReactReplyRestartsPoisonedResumeInPlace(t *testing.T) {
	p, _, _, mgr, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			switch turn {
			case 0:
				return turnAction{narration: "need info", questions: []models.ReactQuestion{{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}}}
			case 1:
				return turnAction{sendError: poisonedResumeError}
			case 2:
				return turnAction{narration: "context restored"}
			default:
				return turnAction{narration: "继续"}
			}
		}
	})
	open := clarifyFirstTurn(p, req)
	if len(open.Questions) == 0 {
		t.Fatal("expected opening question")
	}
	hist := []models.ReactMessage{
		{
			Role: "agent", Text: "need info",
			Questions: []models.ReactQuestion{{ID: "q1", Prompt: "用亮色吗", Options: []models.ReactOption{{ID: "a", Label: "亮色"}}}},
			Parts:     []models.AcpPart{{Kind: "tool", Title: "Read", Summary: "/root/workspace/grasp/README.md"}},
		},
		{Role: "human", Text: "先看截图", Images: []models.PromptImage{{Name: "shot.png", MimeType: "image/png"}}},
		{Role: "human", Text: "默认用亮色主题"},
	}
	reply := p.ReactReply(context.Background(), req, hist, "默认用亮色主题", nil, false)
	if reply.Err != nil || reply.Msg != "继续" {
		t.Fatalf("restarted reply = msg %q err %v", reply.Msg, reply.Err)
	}
	if mgr.createCount() != 1 {
		t.Fatalf("create count = %d, want 1 (same sandbox)", mgr.createCount())
	}
	br := mgr.bridge(0)
	if br.restartCount() != 1 {
		t.Fatalf("restart count = %d, want 1", br.restartCount())
	}
	if br.promptCount() != 4 {
		t.Fatalf("prompts = %d, want 4 (open, failed resume, prime, resend)", br.promptCount())
	}
	prime := br.promptAt(2)
	for _, want := range []string{"会话恢复", "用亮色吗", "亮色", "Read", "shot.png", "get_clarified_requirement"} {
		if !strings.Contains(prime, want) {
			t.Errorf("prime missing %q: %q", want, prime)
		}
	}
	if !strings.Contains(br.promptAt(3), "默认用亮色主题") {
		t.Errorf("resend prompt = %q", br.promptAt(3))
	}
}

func TestAnUnresumedSwitchHandsOffThePriorDialogueOnce(t *testing.T) {
	for _, revise := range []bool{false, true} {
		p, _, _, mgr, req := reactSetup(t, func(int) chatFunc {
			return func(turn int) turnAction {
				if turn == 0 {
					return turnAction{narration: "need info", questions: []models.ReactQuestion{{ID: "q1", Prompt: "用亮色吗", Options: []models.ReactOption{{ID: "a", Label: "亮色"}}}}}
				}
				return turnAction{narration: "继续"}
			}
		})
		clarifyFirstTurn(p, req)
		send := func(hist []models.ReactMessage, human string) ReactTurn {
			if revise {
				return p.ReviseInPlace(context.Background(), req, hist, human, nil)
			}
			return p.ReactReply(context.Background(), req, hist, human, nil, false)
		}
		hist := []models.ReactMessage{
			{Role: "agent", Text: "need info", Questions: []models.ReactQuestion{{ID: "q1", Prompt: "用亮色吗", Options: []models.ReactOption{{ID: "a", Label: "亮色"}}}}},
			{Role: "human", Text: "默认用亮色主题"},
		}
		p.mu.Lock()
		p.sessions[reactKey(req)].contextLost = true
		p.mu.Unlock()
		if reply := send(hist, "默认用亮色主题"); reply.Err != nil {
			t.Fatalf("revise=%v reply: %v", revise, reply.Err)
		}
		br := mgr.bridge(0)
		prime := br.promptAt(1)
		if !strings.Contains(prime, "会话恢复") || !strings.Contains(prime, "用亮色吗") || strings.Contains(prime, "默认用亮色主题") {
			t.Errorf("revise=%v handoff must carry the prior dialogue only: %q", revise, prime)
		}
		if !strings.Contains(br.promptAt(2), "默认用亮色主题") {
			t.Errorf("revise=%v reply prompt = %q", revise, br.promptAt(2))
		}
		hist = append(hist, models.ReactMessage{Role: "agent", Text: "继续"}, models.ReactMessage{Role: "human", Text: "好"})
		if reply := send(hist, "好"); reply.Err != nil {
			t.Fatal(reply.Err)
		}
		handoffs := 0
		for i := 0; i < br.promptCount(); i++ {
			if strings.Contains(br.promptAt(i), "会话恢复") {
				handoffs++
			}
		}
		if handoffs != 1 {
			t.Fatalf("revise=%v handoffs = %d, want 1", revise, handoffs)
		}
	}
}

func TestAnUnresumedSwitchWithoutPriorDialogueSkipsTheHandoff(t *testing.T) {
	p, _, _, mgr, req := reactSetup(t, func(int) chatFunc {
		return func(int) turnAction { return turnAction{narration: "好的"} }
	})
	clarifyFirstTurn(p, req)
	p.mu.Lock()
	p.sessions[reactKey(req)].contextLost = true
	p.mu.Unlock()
	if reply := p.ReactReply(context.Background(), req, []models.ReactMessage{{Role: "human", Text: "开始"}}, "开始", nil, false); reply.Err != nil {
		t.Fatal(reply.Err)
	}
	if n := mgr.bridge(0).promptCount(); n != 2 {
		t.Fatalf("prompts = %d, want 2 (open, reply)", n)
	}
	p.mu.Lock()
	lost := p.sessions[reactKey(req)].contextLost
	p.mu.Unlock()
	if lost {
		t.Fatal("nothing to hand off still left the session marked")
	}
}

func TestWorkflowContextCommandsPreserveNodePrompt(t *testing.T) {
	p, _, _, mgr, req := reactSetup(t, func(int) chatFunc {
		return func(int) turnAction { return turnAction{narration: "reply"} }
	})
	req.Config["prompt"] = "required node task"
	clarifyFirstTurn(p, req)
	history := []models.ReactMessage{
		{Role: "human", Text: "earlier requirement"},
		{Role: "human", Text: "/compact", ContextCommand: "compact"},
		{Role: "agent", Text: "compaction scheduled", ContextCommand: "compact"},
		{Role: "human", Text: "continue"},
	}
	if got := p.ReactReply(context.Background(), req, history, "continue", nil, false); got.Err != nil {
		t.Fatal(got.Err)
	}
	history = append(history,
		models.ReactMessage{Role: "agent", Text: "reply"},
		models.ReactMessage{Role: "human", Text: "/new", ContextCommand: "new"},
		models.ReactMessage{Role: "agent", Text: "started", ContextCommand: "new"},
		models.ReactMessage{Role: "human", Text: "another task"},
	)
	if got := p.ReactReply(context.Background(), req, history, "another task", nil, false); got.Err != nil {
		t.Fatal(got.Err)
	}
	if mgr.createCount() != 1 || mgr.bridge(0).restartCount() != 2 {
		t.Fatal("expected two context resets in the same sandbox")
	}
	compact, fresh := mgr.bridge(0).promptAt(1), mgr.bridge(0).promptAt(2)
	if !strings.Contains(compact, "earlier requirement") || !strings.Contains(compact, "required node task") || strings.Contains(compact, "compaction scheduled") {
		t.Fatalf("compacted workflow prompt = %q", compact)
	}
	if !strings.Contains(fresh, "required node task") || !strings.Contains(fresh, "another task") || strings.Contains(fresh, "earlier requirement") {
		t.Fatalf("fresh workflow prompt = %q", fresh)
	}
}

func TestReactReplyKeepsSessionWhenFailureHadOutput(t *testing.T) {
	p, _, _, mgr, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{narration: "need info", questions: []models.ReactQuestion{{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}}}
			}
			return turnAction{narration: "partial work", sendError: poisonedResumeError}
		}
	})
	if open := clarifyFirstTurn(p, req); len(open.Questions) == 0 {
		t.Fatal("expected opening question")
	}
	hist := []models.ReactMessage{{Role: "agent", Text: "need info"}, {Role: "human", Text: "answer"}}
	reply := p.ReactReply(context.Background(), req, hist, "answer", nil, false)
	if reply.Err == nil || !strings.Contains(reply.Msg, "trouble connecting to the model provider") {
		t.Fatalf("partial failure should stay on the card, got msg %q err %v", reply.Msg, reply.Err)
	}
	if mgr.createCount() != 1 {
		t.Fatalf("create count = %d, want 1", mgr.createCount())
	}
	if mgr.bridge(0).restartCount() != 0 {
		t.Fatal("a turn that already narrated must not restart the agent")
	}
	if mgr.bridge(0).promptCount() != 2 {
		t.Fatalf("prompts = %d, want 2", mgr.bridge(0).promptCount())
	}
}

func TestReactReplyRehydratesAfterSessionLoss(t *testing.T) {
	p, _, store, mgr, req := reactSetup(t, func(attempt int) chatFunc {
		return func(turn int) turnAction {
			if attempt == 0 { // first sandbox: opening turn asks a question
				return turnAction{narration: "need info", questions: []models.ReactQuestion{{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}}}
			}
			// second sandbox: turn 0 is the rehydrate prime, turn 1 is the reply.
			if turn == 0 {
				return turnAction{narration: "context restored"}
			}
			return turnAction{narration: "clarified", produces: clarified()}
		}
	})
	open := clarifyFirstTurn(p, req)
	if len(open.Questions) == 0 {
		t.Fatal("expected opening question")
	}
	// Simulate a lost live session: close the ACP so IsConnected() is false.
	key := reactKey(req)
	p.mu.Lock()
	sess := p.sessions[key]
	p.mu.Unlock()
	if sess == nil {
		t.Fatal("expected a live react session after open")
	}
	sess.acp.Close()

	hist := []models.ReactMessage{{Role: "agent", Text: "need info"}, {Role: "human", Text: "answer"}}
	reply := p.ReactReply(context.Background(), req, hist, "answer", nil, true)
	if !reply.Done {
		t.Fatalf("rehydrated reply should finish, got %+v", reply)
	}
	if _, ok := store.Get("run-r", mcp.ClarifiedRequirementArtifactName); !ok {
		t.Error("clarified requirement not written after rehydrate")
	}
	if mgr.createCount() != 2 {
		t.Errorf("create count = %d, want 2 (open + rehydrate)", mgr.createCount())
	}
	// The rebuilt sandbox's first prompt must be the recovery/prime prompt.
	if prime := mgr.bridge(1).promptAt(0); !strings.Contains(prime, "会话恢复") {
		t.Errorf("rehydrate prime prompt missing recovery marker: %q", prime)
	}
}

func TestReactReplyRehydrateReusesSharedSandbox(t *testing.T) {
	p, _, store, mgr, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			switch turn {
			case 0:
				return turnAction{narration: "need info", questions: []models.ReactQuestion{{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}}}
			case 1:
				return turnAction{narration: "context restored"}
			}
			return turnAction{narration: "clarified", produces: clarified()}
		}
	})
	p.shared = newSharedSandboxes()
	if open := clarifyFirstTurn(p, req); len(open.Questions) == 0 {
		t.Fatal("expected opening question")
	}
	p.mu.Lock()
	sess := p.sessions[reactKey(req)]
	p.mu.Unlock()
	if sess == nil {
		t.Fatal("expected a live react session after open")
	}
	sess.acp.Close()

	hist := []models.ReactMessage{{Role: "agent", Text: "need info"}, {Role: "human", Text: "answer"}}
	if reply := p.ReactReply(context.Background(), req, hist, "answer", nil, true); !reply.Done {
		t.Fatalf("rehydrated reply should finish, got %+v", reply)
	}
	if _, ok := store.Get("run-r", mcp.ClarifiedRequirementArtifactName); !ok {
		t.Error("clarified requirement not written after rehydrate")
	}
	if mgr.createCount() != 1 {
		t.Errorf("create count = %d, want 1 (rehydrate reconnects to the shared sandbox)", mgr.createCount())
	}
	if prime := mgr.bridge(0).promptAt(1); !strings.Contains(prime, "会话恢复") {
		t.Errorf("rehydrate prime prompt missing recovery marker: %q", prime)
	}
}

func TestReactReplyRehydrateFailureNotDone(t *testing.T) {
	p, _, _, mgr, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			return turnAction{narration: "need info", questions: []models.ReactQuestion{{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}}}}
		}
	})
	p.opts.SandboxMaxAttempts = 1
	// Fail the rehydrate sandbox creation (the 2nd Create).
	mgr.createErr = func(attempt int) error {
		if attempt == 1 {
			return errors.New("no capacity")
		}
		return nil
	}
	open := clarifyFirstTurn(p, req)
	if len(open.Questions) == 0 {
		t.Fatal("expected opening question")
	}
	key := reactKey(req)
	p.mu.Lock()
	sess := p.sessions[key]
	p.mu.Unlock()
	sess.acp.Close()

	hist := []models.ReactMessage{{Role: "human", Text: "answer"}}
	reply := p.ReactReply(context.Background(), req, hist, "answer", nil, false)
	if reply.Done {
		t.Error("rehydrate failure must NOT silently finish the node (Done should be false)")
	}
	if !strings.Contains(reply.Msg, "重建") {
		t.Errorf("expected a rebuild-failure message, got %q", reply.Msg)
	}
}

func TestRunAgent_ClaudeCode(t *testing.T) {
	p, _, store, _, _, req := setupProviderBackend(t, clicatalog.BackendClaudeCode, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{narration: "claude ok", produces: map[string]string{"report.md": "cc"}}
		}
	})
	res, err := p.RunAgent(context.Background(), req)
	if err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if res.OutputMd == "" {
		t.Error("expected narration")
	}
	if _, ok := store.Get("run-1", "report.md"); !ok {
		t.Error("produces missing")
	}
	if p.Name() != string(clicatalog.BackendClaudeCode) {
		t.Errorf("Name = %q", p.Name())
	}
}

func TestRunAgent_CodeBuddy(t *testing.T) {
	p, _, store, _, _, req := setupProviderBackend(t, clicatalog.BackendCodeBuddy, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{narration: "buddy ok", produces: map[string]string{"report.md": "cb"}}
		}
	})
	if _, err := p.RunAgent(context.Background(), req); err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if _, ok := store.Get("run-1", "report.md"); !ok {
		t.Error("produces missing")
	}
}

func TestRunAgent_Trae(t *testing.T) {
	p, _, store, _, _, req := setupProviderBackend(t, clicatalog.BackendTrae, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{narration: "trae ok", produces: map[string]string{"report.md": "tr"}}
		}
	})
	if _, err := p.RunAgent(context.Background(), req); err != nil {
		t.Fatalf("RunAgent: %v", err)
	}
	if _, ok := store.Get("run-1", "report.md"); !ok {
		t.Error("produces missing")
	}
}

func TestReact_ClaudeCode(t *testing.T) {
	testReactBackend(t, clicatalog.BackendClaudeCode)
}

func TestReact_CodeBuddy(t *testing.T) {
	testReactBackend(t, clicatalog.BackendCodeBuddy)
}

func TestReact_Trae(t *testing.T) {
	testReactBackend(t, clicatalog.BackendTrae)
}

func testReactBackend(t *testing.T, backend clicatalog.Backend) {
	t.Helper()
	p, _, store, _, req := reactSetupBackend(t, backend, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{narration: "q", questions: []models.ReactQuestion{{ID: "q1", Prompt: "?", Options: []models.ReactOption{{ID: "a", Label: "A"}}}}}
			}
			return turnAction{narration: "done", produces: clarified()}
		}
	})
	open := clarifyFirstTurn(p, req)
	if open.Done {
		t.Fatal("expected pause")
	}
	hist := []models.ReactMessage{{Role: "agent", Text: "q"}, {Role: "human", Text: "a"}}
	reply := p.ReactReply(context.Background(), req, hist, "a", nil, true)
	if !reply.Done {
		t.Fatalf("expected done, got %+v", reply)
	}
	if _, ok := store.Get("run-r", mcp.ClarifiedRequirementArtifactName); !ok {
		t.Error("artifact missing")
	}
}

func samplePendingQuestion() []models.ReactQuestion {
	return []models.ReactQuestion{{
		ID: "q1", Prompt: "scope?",
		Options: []models.ReactOption{
			{ID: "a", Label: "A", Recommended: true},
			{ID: "b", Label: "B"},
		},
	}}
}

// promptsContainOutcomeRetry reports whether any chat prompt on the first
// sandbox looks like DefaultOutcomeRetry (the mis-kill injection).
func promptsContainOutcomeRetry(mgr *fakeManager) bool {
	b := mgr.bridge(0)
	if b == nil {
		return false
	}
	for i := 0; ; i++ {
		p := b.promptAt(i)
		if p == "" {
			return false
		}
		if strings.Contains(p, "立即调用 `node_complete`") || strings.Contains(p, prompts.Text(lang.ZH, prompts.ContractOutcomeRetry, nil)) {
			return true
		}
	}
}

// TestReactAskQuestionNotKilledByForceOutcomeRetry locks the run-ac25c705
// regression: after ask_question (with recommended), force must return
// Questions/Done=false and must not inject DefaultOutcomeRetry.
func TestReactAskQuestionNotKilledByForceOutcomeRetry(t *testing.T) {
	qs := samplePendingQuestion()
	p, _, _, mgr, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{narration: "need info", questions: qs}
			}
			// Reply turn still raises ask_question — previously force discarded
			// qs and finishReact→ensureOutcome injected OutcomeRetry.
			return turnAction{narration: "still clarifying", questions: qs}
		}
	})
	open := clarifyFirstTurn(p, req)
	if open.Done || len(open.Questions) == 0 {
		t.Fatalf("expected opening pause with questions, got Done=%v qs=%d", open.Done, len(open.Questions))
	}
	hist := []models.ReactMessage{{Role: "agent", Text: "need info"}, {Role: "human", Text: "force finish"}}
	reply := p.ReactReply(context.Background(), req, hist, "force finish", nil, true)
	if reply.Done {
		t.Fatal("pending ask_question must not finish under force (OutcomeRetry mis-kill)")
	}
	if len(reply.Questions) == 0 {
		t.Fatal("expected Questions returned for auto_clarify / waiting_human")
	}
	if promptsContainOutcomeRetry(mgr) {
		t.Error("DefaultOutcomeRetry must not be injected while ask_question is pending")
	}
	// Session must stay parked for the next human/auto turn.
	key := reactKey(req)
	p.mu.Lock()
	sess := p.sessions[key]
	p.mu.Unlock()
	if sess == nil {
		t.Fatal("react session must remain open when returning pending Questions")
	}
}

// TestReactAskQuestionSurvivesMaxRoundsCap: max_rounds touch with pending
// ask_question must return Questions, not discard then finishReact/ensure*.
func TestReactAskQuestionSurvivesMaxRoundsCap(t *testing.T) {
	qs := samplePendingQuestion()
	p, _, _, mgr, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{narration: "need info", questions: qs}
			}
			return turnAction{narration: "one more question", questions: qs}
		}
	})
	req.Config["max_rounds"] = 1
	open := clarifyFirstTurn(p, req)
	if open.Done || len(open.Questions) == 0 {
		t.Fatalf("expected opening pause, got Done=%v qs=%d", open.Done, len(open.Questions))
	}
	// history has 1 human → humanTurns=2 >= max_rounds=1 ⇒ cap reached.
	hist := []models.ReactMessage{{Role: "agent", Text: "need info"}, {Role: "human", Text: "answer"}}
	reply := p.ReactReply(context.Background(), req, hist, "answer", nil, false)
	if reply.Done {
		t.Fatal("pending ask_question must outrank max_rounds finish")
	}
	if len(reply.Questions) == 0 {
		t.Fatal("expected Questions returned at cap")
	}
	if promptsContainOutcomeRetry(mgr) {
		t.Error("OutcomeRetry must not run when pending questions survive the cap")
	}
}

// TestReactPendingDuringEnsureStructuredReturnsQuestions: finish path with no
// initial qs enters ensureStructured; if the agent then ask_question, abort
// StructuredRetry/OutcomeRetry and return Questions (Done=false).
func TestReactPendingDuringEnsureStructuredReturnsQuestions(t *testing.T) {
	qs := samplePendingQuestion()
	p, _, _, mgr, req := reactSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn <= 1 {
				// No questions → confirm → finishReact → ensureStructured re-prompt.
				return turnAction{narration: "wrapping up"}
			}
			// StructuredRetry turn raises ask_question instead of set_*.
			return turnAction{narration: "need a decision first", questions: qs}
		}
	})
	if first := clarifyFirstTurn(p, req); first.Done {
		t.Fatal("a reply without confirm must not finish")
	}
	hist := []models.ReactMessage{{Role: "human", Text: "start"}, {Role: "agent", Text: "wrapping up"}, {Role: "human", Text: "ok"}}
	open := p.ReactReply(context.Background(), req, hist, "ok", nil, true)
	if open.Done {
		t.Fatal("pending raised during ensureStructured must not Done-finish")
	}
	if len(open.Questions) == 0 {
		t.Fatal("expected Questions from ensureStructured abort")
	}
	if promptsContainOutcomeRetry(mgr) {
		t.Error("must stop before OutcomeRetry when pending appears in ensureStructured")
	}
	key := reactKey(req)
	p.mu.Lock()
	sess := p.sessions[key]
	p.mu.Unlock()
	if sess == nil {
		t.Fatal("session must stay open after ensure* pending abort")
	}
}

func approveSetup(t *testing.T, chatFor func(attempt int) chatFunc) (*acpProvider, *mcp.Host, *memStore, *fakeManager, NodeReq) {
	t.Helper()
	p, host, store, mgr, req := reactSetup(t, chatFor)
	req.NodeType = "agent"
	req.Caps = testClarifyCaps
	req.Config = map[string]any{"agent_profile": "react-agent"}
	return p, host, store, mgr, req
}

func approveProduces() map[string]string {
	return map[string]string{
		mcp.ClarifiedRequirementArtifactName: mcp.MinimalValidClarifiedRequirementJSON,
		mcp.PlanArtifactName:                 `{"goals":[{"id":"g1","title":"目标"}]}`,
	}
}

func TestReactApproveOpenParksWithoutChat(t *testing.T) {
	chatted := false
	p, _, _, mgr, req := approveSetup(t, func(int) chatFunc {
		return func(int) turnAction {
			chatted = true
			t.Error("approve ReactOpen must not streamChat")
			return turnAction{}
		}
	})
	open := p.ReactOpen(context.Background(), req)
	if open.Done {
		t.Fatal("approve open must park, not finish")
	}
	if open.Msg != "" || len(open.Questions) != 0 {
		t.Fatalf("approve open must be empty idle, got msg=%q qs=%d", open.Msg, len(open.Questions))
	}
	if chatted {
		t.Fatal("approve open must not chat")
	}
	if mgr.createCount() != 1 {
		t.Errorf("create count = %d, want 1", mgr.createCount())
	}
	if mgr.bridge(0).promptAt(0) != "" {
		t.Fatalf("open must not send a prompt, got %q", mgr.bridge(0).promptAt(0))
	}
	if !p.HasLiveSession(req.RunID, req.NodeID) {
		t.Fatal("expected parked live session")
	}
}

func TestReactApproveFirstReplyInjectsContract(t *testing.T) {
	p, _, store, mgr, req := approveSetup(t, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{narration: "aligned", produces: approveProduces()}
		}
	})
	req.Vars = map[string]any{"feature": "邮箱验证码登录"}
	mgr.blobs = blob.NewMemory()
	imgs, err := blob.IngestPromptImages(context.Background(), mgr.blobs, []models.PromptImage{{Data: "iVBORw0KGgo=", MimeType: "image/png", Name: "shot.png"}})
	if err != nil {
		t.Fatal(err)
	}
	req.PromptImages = imgs
	open := p.ReactOpen(context.Background(), req)
	if open.Done || len(open.Questions) != 0 {
		t.Fatalf("expected idle park, got Done=%v qs=%d", open.Done, len(open.Questions))
	}
	hist := []models.ReactMessage{{Role: "human", Text: "做邮箱登录"}}
	reply := p.ReactReply(context.Background(), req, hist, "做邮箱登录", nil, false)
	if reply.Err != nil {
		t.Fatalf("reply: %v", reply.Err)
	}
	prompt := mgr.bridge(0).promptAt(0)
	for _, want := range []string{"做邮箱登录", "## 用户消息", "set_clarified_requirement", "邮箱验证码登录", "真实分歧"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("first reply prompt missing %q:\n%s", want, prompt)
		}
	}
	if mgr.bridge(0).imageCountAt(0) != 1 {
		t.Fatalf("first reply should attach run var images, got %d", mgr.bridge(0).imageCountAt(0))
	}
	if strings.Contains(prompt, "本轮输出契约") {
		t.Fatal("opening approve turn must not append dual-write contract")
	}
	if strings.Contains(prompt, "node_complete") {
		t.Fatalf("Phase1 first reply must not mention node_complete:\n%s", prompt)
	}
	if reply.Done {
		t.Fatal("ordinary approve reply must not finish")
	}
	if _, ok := store.Get("run-r", mcp.ClarifiedRequirementArtifactName); !ok {
		t.Error("clarified requirement not written")
	}
	if _, ok := store.Get("run-r", mcp.PlanArtifactName); !ok {
		t.Error("plan not written")
	}
}

func TestReactApproveRehydrateSkipsPrime(t *testing.T) {
	p, _, _, mgr, req := approveSetup(t, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{narration: "aligned", produces: approveProduces()}
		}
	})
	open := p.ReactOpen(context.Background(), req)
	if open.Done {
		t.Fatal("expected park")
	}
	key := reactKey(req)
	p.mu.Lock()
	sess := p.sessions[key]
	p.mu.Unlock()
	if sess == nil {
		t.Fatal("expected live session")
	}
	sess.acp.Close()

	hist := []models.ReactMessage{{Role: "human", Text: "做邮箱登录"}}
	reply := p.ReactReply(context.Background(), req, hist, "做邮箱登录", nil, false)
	if reply.Err != nil {
		t.Fatalf("reply: %v", reply.Err)
	}
	if mgr.createCount() != 2 {
		t.Errorf("create count = %d, want 2 (open + rehydrate)", mgr.createCount())
	}
	prime := mgr.bridge(1).promptAt(0)
	if strings.Contains(prime, "会话恢复") {
		t.Errorf("approve first-turn rehydrate must not prime with recovery chat: %q", prime)
	}
	for _, want := range []string{"做邮箱登录", "set_clarified_requirement", "真实分歧"} {
		if !strings.Contains(prime, want) {
			t.Errorf("rehydrated first reply missing %q: %q", want, prime)
		}
	}
	if strings.Contains(prime, "本轮输出契约") {
		t.Errorf("opening approve turn must not append dual-write contract: %q", prime)
	}
}

func TestReactApproveRetryAfterFailedOpenStillInjects(t *testing.T) {
	p, _, _, mgr, req := approveSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{sendError: "boom"}
			}
			return turnAction{narration: "aligned", produces: approveProduces()}
		}
	})
	open := p.ReactOpen(context.Background(), req)
	if open.Done {
		t.Fatal("expected park")
	}
	first := p.ReactReply(context.Background(), req, []models.ReactMessage{{Role: "human", Text: "做登录"}}, "做登录", nil, false)
	if first.Err == nil && !strings.Contains(first.Msg, "澄清回复失败") {
		t.Fatalf("expected first reply to fail, got msg=%q err=%v", first.Msg, first.Err)
	}
	hist := []models.ReactMessage{
		{Role: "human", Text: "做登录"},
		{Role: "agent", Text: first.Msg},
		{Role: "human", Text: "再试一次"},
	}
	reply := p.ReactReply(context.Background(), req, hist, "再试一次", nil, false)
	if reply.Err != nil {
		t.Fatalf("retry: %v", reply.Err)
	}
	prompt := mgr.bridge(0).promptAt(1)
	for _, want := range []string{"再试一次", "set_clarified_requirement", "真实分歧"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("retry prompt missing %q:\n%s", want, prompt)
		}
	}
}

// TestReactApproveClearsPrematureOutcome locks g1.1: !force must ClearOutcome and
// stay Done=false even when the agent called node_complete during the turn.
func TestReactApproveClearsPrematureOutcome(t *testing.T) {
	p, host, _, _, req := approveSetup(t, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{narration: "aligned", produces: approveProduces(), outcome: true}
		}
	})
	open := p.ReactOpen(context.Background(), req)
	if open.Done {
		t.Fatal("expected park")
	}
	hist := []models.ReactMessage{{Role: "human", Text: "做登录"}}
	reply := p.ReactReply(context.Background(), req, hist, "做登录", nil, false)
	if reply.Err != nil {
		t.Fatalf("reply: %v", reply.Err)
	}
	if reply.Done {
		t.Fatal("ordinary approve reply must not finish even after premature node_complete")
	}
	if host.HasOutcome(req.RunID, req.NodeID) {
		t.Fatal("premature node_complete must be cleared on !force approve")
	}
	if _, st := host.PeekOutcomeArtifact(req.RunID); st != mcp.OutcomeArtifactAbsent {
		t.Fatalf("audit node_complete.json must be cleared, state=%v", st)
	}
}

// TestReactApproveForceCompletesWithOutcome locks g1.2: force runs
// ensureRequiredProducts + ensureOutcome; products + node_complete → Done.
func TestReactApproveForceCompletesWithOutcome(t *testing.T) {
	p, host, store, mgr, req := approveSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			// turn 0: ordinary align; turn 1: force confirm with products+outcome
			if turn == 0 {
				return turnAction{narration: "aligned", produces: approveProduces()}
			}
			return turnAction{narration: "finishing", produces: approveProduces(), outcome: true}
		}
	})
	_ = p.ReactOpen(context.Background(), req)
	hist := []models.ReactMessage{{Role: "human", Text: "做登录"}}
	idle := p.ReactReply(context.Background(), req, hist, "做登录", nil, false)
	if idle.Done {
		t.Fatal("pre-confirm reply must stay open")
	}
	hist = append(hist,
		models.ReactMessage{Role: "agent", Text: idle.Msg},
		models.ReactMessage{Role: "human", Text: "确认并流转"},
	)
	force := p.ReactReply(context.Background(), req, hist, "确认并流转", nil, true)
	if force.Err != nil {
		t.Fatalf("force: %v", force.Err)
	}
	if !force.Done {
		t.Fatalf("force with products+outcome must complete, got %+v", force)
	}
	if !host.HasOutcome(req.RunID, req.NodeID) {
		t.Fatal("force path must keep node_complete mark")
	}
	if host.ToolsListGeneration(req.RunID) < 1 {
		t.Fatal("force path must bump tools list generation (HTTP invalidation state)")
	}
	if !host.OutcomeAllowed(req.RunID) {
		t.Fatal("force path must leave outcome tool allowed")
	}
	// Agents that read MCP tools only at start (Cursor) are restarted by the
	// bridge when the confirm turn carries a newer generation than connect.
	// Event-log readers connect without one, which the bridge ignores.
	sent := slices.DeleteFunc(mgr.bridge(0).toolGenerations(), func(s string) bool { return strings.HasSuffix(s, "=<nil>") })
	if !slices.Equal(sent, []string{"connect=0", "chat=0", "chat=1"}) {
		t.Fatalf("tool generations sent = %v", sent)
	}
	for _, name := range []string{mcp.ClarifiedRequirementArtifactName, mcp.PlanArtifactName} {
		if _, ok := store.Get("run-r", name); !ok {
			t.Errorf("missing %s after force", name)
		}
	}
	prompt := mgr.bridge(0).promptAt(1)
	for _, want := range []string{"确认流转", "node_complete", "set_clarified_requirement", "set_plan",
		"平台已核对", "不要重复写入产物"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("force prompt missing %q:\n%s", want, prompt)
		}
	}
}

// TestReactApproveForceOmitsReadyNoteWhenProductsIncomplete: missing plan or
// leftover open_questions keep the confirm prompt at the full reconcile wording.
func TestReactApproveForceOmitsReadyNoteWhenProductsIncomplete(t *testing.T) {
	p, _, _, mgr, req := approveSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{narration: "aligned", produces: map[string]string{
					mcp.ClarifiedRequirementArtifactName: mcp.MinimalValidClarifiedRequirementJSON,
				}}
			}
			return turnAction{narration: "finishing", produces: approveProduces(), outcome: true}
		}
	})
	_ = p.ReactOpen(context.Background(), req)
	hist := []models.ReactMessage{{Role: "human", Text: "做登录"}}
	idle := p.ReactReply(context.Background(), req, hist, "做登录", nil, false)
	if idle.Done {
		t.Fatal("pre-confirm reply must stay open")
	}
	hist = append(hist,
		models.ReactMessage{Role: "agent", Text: idle.Msg},
		models.ReactMessage{Role: "human", Text: "确认并流转"},
	)
	force := p.ReactReply(context.Background(), req, hist, "确认并流转", nil, true)
	if force.Err != nil {
		t.Fatalf("force: %v", force.Err)
	}
	prompt := mgr.bridge(0).promptAt(1)
	if strings.Contains(prompt, "平台已核对") {
		t.Fatalf("incomplete products must not get the ready note:\n%s", prompt)
	}
	for _, want := range []string{"确认流转", "node_complete", "set_clarified_requirement", "set_plan"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("force prompt missing %q:\n%s", want, prompt)
		}
	}
}

// TestReactApproveFirstForceInjectsReadyNoteWhenAlreadySettled: first-message
// confirm (open-prompt + force) still appends the skip-rewrite note when the
// store already holds both products.
func TestReactApproveFirstForceInjectsReadyNoteWhenAlreadySettled(t *testing.T) {
	p, host, _, mgr, req := approveSetup(t, func(int) chatFunc {
		return func(int) turnAction {
			return turnAction{narration: "finishing", produces: approveProduces(), outcome: true}
		}
	})
	tok := req.Token
	if _, err := host.WriteArtifact(req.RunID, tok, req.NodeID, mcp.ClarifiedRequirementArtifactName,
		mcp.MinimalValidClarifiedRequirementJSON, "json"); err != nil {
		t.Fatal(err)
	}
	if _, err := host.WriteArtifact(req.RunID, tok, req.NodeID, mcp.PlanArtifactName,
		`{"goals":[{"id":"g1","title":"目标"}]}`, "json"); err != nil {
		t.Fatal(err)
	}
	_ = p.ReactOpen(context.Background(), req)
	hist := []models.ReactMessage{{Role: "human", Text: "确认并流转"}}
	force := p.ReactReply(context.Background(), req, hist, "确认并流转", nil, true)
	if force.Err != nil {
		t.Fatalf("force: %v", force.Err)
	}
	prompt := mgr.bridge(0).promptAt(0)
	for _, want := range []string{"确认流转", "平台已核对", "不要重复写入产物", "## 用户消息"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("first-message force prompt missing %q:\n%s", want, prompt)
		}
	}
}

// Ordinary ReAct turns carry the human's message verbatim, and「确认并流转」
// appends the reconcile instruction only: no hidden turn follows it, and the
// session stays parked for the engine's git and handoff checks.
func TestReactConfirmRunsNoExtraTurn(t *testing.T) {
	p, _, _, mgr, req := approveSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			switch turn {
			case 0, 1:
				return turnAction{narration: "aligned", produces: approveProduces()}
			case 2:
				return turnAction{narration: "已按聊天记录补齐产物",
					produces: approveProduces(), outcome: true}
			default:
				return turnAction{narration: "unexpected extra turn"}
			}
		}
	})
	_ = p.ReactOpen(context.Background(), req)

	hist := []models.ReactMessage{{Role: "human", Text: "做登录"}}
	opening := p.ReactReply(context.Background(), req, hist, "做登录", nil, false)
	hist = append(hist, models.ReactMessage{Role: "agent", Text: opening.Msg})

	hist = append(hist, models.ReactMessage{Role: "human", Text: "去掉下拉"})
	idle := p.ReactReply(context.Background(), req, hist, "去掉下拉", nil, false)
	if got := mgr.bridge(0).promptAt(1); got != "去掉下拉" {
		t.Fatalf("ordinary turn must send the human message verbatim, got:\n%s", got)
	}

	hist = append(hist,
		models.ReactMessage{Role: "agent", Text: idle.Msg},
		models.ReactMessage{Role: "human", Text: "确认并流转"},
	)
	force := p.ReactReply(context.Background(), req, hist, "确认并流转", nil, true)
	if force.Err != nil || !force.Done {
		t.Fatalf("force: %+v", force)
	}
	if force.Msg != "已按聊天记录补齐产物" {
		t.Fatalf("confirm narration = %q", force.Msg)
	}
	reconcile := mgr.bridge(0).promptAt(2)
	for _, want := range []string{"确认流转", "完整聊天记录", "set_plan", "确认并流转"} {
		if !strings.Contains(reconcile, want) {
			t.Fatalf("reconcile prompt missing %q:\n%s", want, reconcile)
		}
	}
	if extra := mgr.bridge(0).promptAt(3); extra != "" {
		t.Fatalf("confirm must not send another turn after node_complete:\n%s", extra)
	}
	if !p.HasLiveSession(req.RunID, req.NodeID) {
		t.Fatal("a finished confirm keeps the session parked until the engine retires it")
	}
}

// TestReactApproveForceNudgesMissingOutcome locks g1.2: force without
// node_complete injects OutcomeRetry via ensureOutcome.
func TestReactApproveForceNudgesMissingOutcome(t *testing.T) {
	p, host, _, mgr, req := approveSetup(t, func(int) chatFunc {
		return func(turn int) turnAction {
			if turn == 0 {
				return turnAction{narration: "aligned", produces: approveProduces()}
			}
			// Force turn + ensureOutcome retries: products only, never outcome.
			return turnAction{narration: "still no mark", produces: approveProduces()}
		}
	})
	_ = p.ReactOpen(context.Background(), req)
	hist := []models.ReactMessage{{Role: "human", Text: "做登录"}}
	idle := p.ReactReply(context.Background(), req, hist, "做登录", nil, false)
	hist = append(hist,
		models.ReactMessage{Role: "agent", Text: idle.Msg},
		models.ReactMessage{Role: "human", Text: "确认并流转"},
	)
	force := p.ReactReply(context.Background(), req, hist, "确认并流转", nil, true)
	if force.Err != nil {
		t.Fatalf("force: %v", force.Err)
	}
	if !force.Done {
		t.Fatal("ensureOutcome fail-closed still returns Done so engine can reject missing mark")
	}
	if host.HasOutcome(req.RunID, req.NodeID) {
		t.Fatal("outcome must remain absent when agent never calls node_complete")
	}
	if !promptsContainOutcomeRetry(mgr) {
		t.Fatal("force without node_complete must inject OutcomeRetry")
	}
}
