package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
)

// fakeProvider is a deterministic test double for runtime.ExecProvider used
// only by the FSM engine unit tests (no Docker / network). It writes the
// declared produces artifact through the run-scoped MCP host, exactly as the
// real provider harvests one from the sandbox, so the produces-contract and
// FSM routing logic can be exercised offline. This lives in _test code only;
// the product ships no mock execution.
type fakeProvider struct {
	host *mcp.Host

	// Test-injectable failure script (default off): failLeft[nodeID] forced
	// failures with reason, so rollback / routeFailure / last_error carry can
	// be exercised. seenVars records the vars each node saw for assertions.
	mu       sync.Mutex
	failLeft map[string]int
	reason   string
	seenVars map[string]map[string]any
	// seenUpstream records the UpstreamHandoff each node received.
	seenUpstream map[string]*models.UpstreamHandoff
	// promptImages records PromptImages from each node for integration tests.
	promptImages map[string][]models.PromptImage
	// reattached records the ReattachSandbox each node's RunAgent received.
	reattached map[string]string

	// clarify controls (test-only): reactPending keeps the dialogue open for N
	// more replies (each returns Done:false with a follow-up question);
	// reactSkipProduces makes the confirm turn write no products so the
	// contract fails and routeFailure is exercised.
	reactPending int
	// resumed records the history each ReactResume (carried dialogue) received.
	resumed           map[string][]models.ReactMessage
	reactSkipProduces bool
	// clarifySkipPlan writes clarified_requirement.json but not plan.json so
	// the two-product clarify contract fails.
	clarifySkipPlan bool
	// clarifyWriteOptional also writes optional products so their lift is tested.
	clarifyWriteOptional bool
	// reactForceStayOpen: force=true still returns Done:false (pending ask_question).
	reactForceStayOpen bool
	// reactInterrupted: force wrap-up returns Done:false + Interrupted (timeout).
	reactInterrupted bool
	// reactChatErr: force wrap-up returns Done with this send/chat error
	// (finishReact's agent-chat failure). The dialogue must stay open.
	reactChatErr error
	// sandboxBusy / sandboxDesynced drive SessionBridgeInspector for confirm-gate tests.
	// sandboxBridgeClient supplies a real bridge for the in-flight echo test.
	sandboxBridgeClient *sandbox.ACPClient
	sandboxBusy         bool
	sandboxDesynced     bool
	sandboxRunningOp    string
	sandboxLastDone     string
	sandboxWaiting      int
	abortOK             bool
	abortCalls          int
	// reactSetupErr, when set, makes ReactOpen fail with a sandbox setup error.
	reactSetupErr error
	// reactOpenRouteApplied / reactOpenNotice simulate a sandbox reset that
	// reports the route, so visit-model writes can be checked against it.
	reactOpenRouteApplied bool
	reactOpenNotice       apperr.Code
	chatRoutes            []chatRouteSnap
	// reactTools are extra tool_call events a follow-up ReactReply turn reports.
	reactTools []models.AcpEvent

	// skipOutcome (test-only): when true, do not call node_complete so the
	// engine's missing-mark path can be exercised.
	skipOutcome bool
	// skipOutcomeLeft (test-only): when > 0, skip node_complete for that many
	// RunAgent calls (decrementing), then resume normal emitOutcome. Used to
	// exercise empty-MCP-surface auto-retry recovery.
	skipOutcomeLeft int
	// outcomeFailed (test-only): node_complete with status=failed.
	outcomeFailed bool
	// outcomeBeforeFail (test-only): when a forced failLeft failure fires,
	// emit node_complete first so tests can assert stale marks are cleared
	// before the next attempt (RunAgent error skips TakeOutcome).
	outcomeBeforeFail bool

	// visual control (test-only): when true a visual node finishes without
	// writing page.html, so execVisual's contract-miss path is exercised.
	visualSkipProduces bool
	// visualBodyByNode optionally overrides the HTML written for a visual node
	// so dual-visual independence tests can assert distinct pages.
	visualBodyByNode map[string]string

	// structuredSkipProduces (test-only): when true a framework node finishes
	// without writing its reserved structured JSON, so finalizeStructured's
	// contract-miss path (retryable=false) can be exercised.
	structuredSkipProduces bool

	// skipStructuredAfter (test-only): when > 0, that many RunAgent visits may
	// write structured products and later visits skip them. 0 is unrestricted.
	skipStructuredAfter int
	structuredVisits    int

	// recordCalls (test-only): when true the fake issues a real built-in MCP
	// tool call through the run-scoped JSON-RPC endpoint (ServeRPC) on each turn,
	// so the recorded per-node MCP call trace (StateRun.McpCalls) can be asserted
	// end-to-end. Off by default so other engine tests are unaffected.
	recordCalls bool

	// structuredBodies overrides the default fake JSON for a node id (test/review).
	structuredBodies map[string]string

	// structuredBodySeq (test-only) yields one body per RunAgent call for a node
	// id, so a retried framework node writes a DIFFERENT structured product on
	// each attempt (e.g. fail-with-screenshots then pass-with-screenshots),
	// exercising per-iteration output snapshots. Drains to structuredBodies / the
	// default once the sequence is exhausted.
	structuredBodySeq map[string][]string

	// failWithEvents (test-only): when RunAgent fails, attach these events to
	// NodeResult so engine err-path Events persist can be asserted.
	failWithEvents []models.AcpEvent

	// review controls (test-only): reviseCalls counts ReviseInPlace per node id;
	// retired records nodes whose parked session was released.
	reviseCalls map[string]int
	retired     map[string]bool
	// wrapUpCalls counts CheckGit per node id; wrapUpAfterRetire is set if
	// the git check ran after RetireSession (ordering bug).
	wrapUpCalls       map[string]int
	wrapUpAfterRetire bool
	wrapUpMsg         string
	// confirmCalls counts review confirm finalize turns (ReviseInPlace with
	// ReviewConfirmFinalize) per node id; wrapUpBeforeConfirm is set if a git
	// check ran on a review node before its finalize turn (ordering bug: the
	// product edits must land before anything is committed). confirmMsg is
	// that turn's narration; confirmSkipOutcome makes it skip node_complete.
	confirmCalls        map[string]int
	wrapUpBeforeConfirm bool
	confirmMsg          string
	confirmSkipOutcome  bool
	// handoffChecks counts EnsureHandoff per node id and handoffPrompts the
	// calls that re-prompted (no current node_complete); handoffCheckMsg is the
	// re-prompt's narration and handoffCheckOutcome makes it leave a fresh
	// node_complete.
	handoffChecks       map[string]int
	handoffPrompts      map[string]int
	handoffCheckMsg     string
	handoffCheckOutcome bool
	// handoffText (test-only) overrides the handoff node_complete carries.
	handoffText string
	// reactReplyCalls counts ReactReply invocations per node id (assert review
	// force no longer routes through Agent wrap-up).
	reactReplyCalls map[string]int
	// reactHumans records the prompt text of every ReactReply call in order.
	reactHumans []string
	// reviseErr (test-only): when set, ReviseInPlace returns this error (and
	// optionally skips writing products when reviseSkipWrite is true).
	reviseErr       error
	reviseSkipWrite bool

	// agentUsage (test-only): when set, RunAgent attaches this Usage so review
	// enter/saveState paths can assert StateRun.Usage is preserved across pause.
	agentUsage *models.TokenUsage
	// agentUsageByModel (test-only): per-model breakdown paired with agentUsage.
	agentUsageByModel models.TokenUsageByModel
	// agentExecution (test-only): the route RunAgent reports for its run.
	agentExecution *models.ChatExecution
	// reviseUsage (test-only): when set, ReviseInPlace returns this Usage delta
	// so flushTokenUsage on review/gate-react revise turns can be asserted.
	reviseUsage *models.TokenUsage
	// reviseHold (test-only): when non-nil, ReviseInPlace blocks until the
	// channel is closed (simulates a long in-flight turn for Cancel/ready tests).
	reviseHold <-chan struct{}
	// steerStatus (test-only): SteerSessionTurn's answer, recorded in steered.
	steerStatus sandbox.SteerStatus
	steered     []string
	// reviseHook (test-only): called with the human prompt on every
	// ReviseInPlace, e.g. to simulate the agent calling live_update.
	reviseHook func(req runtime.NodeReq, human string)
	// Live marker scanner controls (test-only).
	liveMarkers    []string
	liveScanErr    error
	liveNotParked  bool
	liveGuardCalls int
	// reactHold (test-only): same for ReactReply / clarify session Cancel.
	reactHold <-chan struct{}
	// reactScript (test-only): replies returned, in order, by the next
	// non-force ReactReply calls (after reactHold releases).
	reactScript []runtime.ReactTurn
	// reactUsage (test-only): when set, ReactReply returns this Usage delta so
	// the visit a clarify turn's tokens land on can be asserted.
	reactUsage *models.TokenUsage

	// Takeover controls (test-only). runHold[nodeID], when set, makes RunAgent
	// block (after writing products) until the channel closes or ctx is
	// cancelled; runStarted receives the node id once the hold begins.
	// runIgnoreCancel makes a held RunAgent finish successfully even when
	// its ctx was cancelled (models a turn completing at the same instant).
	// takeoverParks counts ctx cancellations with ErrNodeTakenOver.
	runHold         map[string]chan struct{}
	runStarted      chan string
	runIgnoreCancel bool
	takeoverParks   int
	runAgentCalls   map[string]int
	// runPanic makes RunAgent panic for the node (S7 settle-on-panic test).
	runPanic map[string]bool
}

// nextStructuredBody returns the reserved-artifact body to write for nodeID on
// this call: the next scripted sequence entry when present, else the static
// per-node override, else the caller's default.
func (f *fakeProvider) nextStructuredBody(nodeID, def string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if seq := f.structuredBodySeq[nodeID]; len(seq) > 0 {
		body := seq[0]
		f.structuredBodySeq[nodeID] = seq[1:]
		return body
	}
	if b, ok := f.structuredBodies[nodeID]; ok {
		return b
	}
	return def
}

func (f *fakeProvider) Name() string { return "fake-test" }

// emitCall issues one recorded list_artifacts call via the JSON-RPC endpoint so
// it is attributed to the currently-active node and lands on that execution's
// StateRun.McpCalls (only when recordCalls is enabled).
func (f *fakeProvider) emitCall(req runtime.NodeReq) {
	if !f.recordCalls {
		return
	}
	f.host.ServeRPC(req.RunID, req.Token, []byte(
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_artifacts","arguments":{}}}`))
}

// emitAsk issues a recorded ask_question call via the JSON-RPC endpoint. Besides
// recording the trace, callTool sets the pending questions, so react turns can
// Take them exactly as the direct SetPendingQuestions path does.
func (f *fakeProvider) emitAsk(req runtime.NodeReq) {
	f.host.ServeRPC(req.RunID, req.Token, []byte(
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ask_question","arguments":{"questions":[{"prompt":"补充?","options":["A","B"]}]}}}`))
}

// emitOutcome records node_complete for the active node (unless skipOutcome /
// skipOutcomeLeft suppress it).
func (f *fakeProvider) emitOutcome(req runtime.NodeReq, outputs map[string]any) {
	f.mu.Lock()
	skip := f.skipOutcome
	if !skip && f.skipOutcomeLeft > 0 {
		f.skipOutcomeLeft--
		skip = true
	}
	failed := f.outcomeFailed
	handoff := f.handoffText
	f.mu.Unlock()
	if skip {
		return
	}
	if handoff == "" {
		handoff = "fake handoff from " + req.NodeID
	}
	status := "success"
	args := map[string]any{"status": status, "summary": "fake ok"}
	if failed {
		args["status"] = "failed"
		args["error"] = "fake outcome failed"
		args["summary"] = "fake outcome failed"
	}
	if len(outputs) > 0 {
		args["outputs"] = outputs
	}
	if len(req.Downstream) > 0 {
		args["handoff"] = handoff
	}
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "node_complete", "arguments": args},
	})
	f.host.ServeRPC(req.RunID, req.Token, body)
}

func (f *fakeProvider) recordAndMaybeFail(req runtime.NodeReq) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.seenVars == nil {
		f.seenVars = map[string]map[string]any{}
	}
	snap := map[string]any{}
	for k, v := range req.Vars {
		snap[k] = v
	}
	f.seenVars[req.NodeID] = snap
	if f.seenUpstream == nil {
		f.seenUpstream = map[string]*models.UpstreamHandoff{}
	}
	f.seenUpstream[req.NodeID] = req.UpstreamHandoff
	if req.ReattachSandbox != "" {
		if f.reattached == nil {
			f.reattached = map[string]string{}
		}
		f.reattached[req.NodeID] = req.ReattachSandbox
	}
	if f.promptImages == nil {
		f.promptImages = map[string][]models.PromptImage{}
	}
	if len(req.PromptImages) > 0 {
		copied := make([]models.PromptImage, len(req.PromptImages))
		copy(copied, req.PromptImages)
		f.promptImages[req.NodeID] = copied
	}
	if f.failLeft != nil && f.failLeft[req.NodeID] > 0 {
		f.failLeft[req.NodeID]--
		reason := f.reason
		if reason == "" {
			reason = "forced failure"
		}
		return fmt.Errorf("%s", reason)
	}
	return nil
}

func (f *fakeProvider) varsFor(nodeID string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seenVars[nodeID]
}

func (f *fakeProvider) lastPromptImages(nodeID string) []models.PromptImage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.promptImages[nodeID]
}

func (f *fakeProvider) RunAgent(ctx context.Context, req runtime.NodeReq) (runtime.NodeResult, error) {
	f.mu.Lock()
	if f.runAgentCalls == nil {
		f.runAgentCalls = map[string]int{}
	}
	f.runAgentCalls[req.NodeID]++
	if f.runPanic[req.NodeID] {
		f.mu.Unlock()
		panic("fake provider panic")
	}
	hold := f.runHold[req.NodeID]
	started := f.runStarted
	ignore := f.runIgnoreCancel
	f.mu.Unlock()
	if hold != nil {
		if started != nil {
			started <- req.NodeID
		}
		select {
		case <-hold:
		case <-ctx.Done():
			if ignore {
				<-hold
				break
			}
			if errors.Is(context.Cause(ctx), runtime.ErrNodeTakenOver) {
				f.mu.Lock()
				f.takeoverParks++
				usage, execution := models.CloneTokenUsage(f.agentUsage), f.agentExecution
				f.mu.Unlock()
				return runtime.NodeResult{OutputMd: "partial narration", Events: []models.AcpEvent{
					{Kind: "thought", Text: "auto thinking"},
					{Kind: "tool_call", Title: "edit main.go"},
					{Kind: "message", Text: "partial narration"}}, Usage: usage, Execution: execution}, runtime.ErrNodeTakenOver
			}
			return runtime.NodeResult{}, ctx.Err()
		}
	}
	if err := f.recordAndMaybeFail(req); err != nil {
		f.mu.Lock()
		beforeFail := f.outcomeBeforeFail
		// Stale-mark tests set skipOutcome for the success attempt; still emit
		// on the failing attempt so the buffer is non-empty across the retry.
		savedSkip := f.skipOutcome
		if beforeFail {
			f.skipOutcome = false
		}
		f.mu.Unlock()
		if beforeFail {
			f.emitOutcome(req, map[string]any{"stale": true})
			f.mu.Lock()
			f.skipOutcome = savedSkip
			f.mu.Unlock()
		}
		f.mu.Lock()
		events := f.failWithEvents
		f.mu.Unlock()
		return runtime.NodeResult{Events: events}, err
	}
	f.emitCall(req)
	content := fmt.Sprintf("# %s (fake)\n\nprofile=%v\n", req.NodeID, req.Config["agent_profile"])
	out := map[string]any{"content": content}
	out["prompt"], _ = req.Config["prompt"].(string)
	// Agents that commit code publish a name→branch map (exported as a var).
	if req.Caps.CommitsCode() {
		out["branches"] = `{"app":"feature/impl"}`
	}
	// A preview-only Agent registers one preview so its review has something to show.
	if req.Caps.CanPreview() && len(req.Caps.Writes) == 0 && f.host != nil {
		f.host.PutPreviewPortForTest(req.RunID, req.NodeID, 5173, "前端")
	}
	// Write every declared product so the engine's contract enforcement is
	// satisfied offline; the skip knobs exercise the contract-miss paths.
	if err := f.writeDeclaredProducts(req); err != nil {
		return runtime.NodeResult{}, err
	}
	var outcomeOut map[string]any
	f.emitOutcome(req, outcomeOut)
	f.mu.Lock()
	usage := models.CloneTokenUsage(f.agentUsage)
	byModel := models.CloneTokenUsageByModel(f.agentUsageByModel)
	execution := f.agentExecution
	f.mu.Unlock()
	return runtime.NodeResult{OutputMd: content, Outputs: out, Usage: usage, UsageByModel: byModel, Execution: execution}, nil
}

// fakeStructured returns the artifact name and a minimal valid body for a
// product schema.
func fakeStructured(schema string) (name, body string) {
	switch schema {
	case models.SchemaPlan:
		return mcp.PlanArtifactName, `{"goals":[{"id":"g1","title":"目标","status":"done"}]}`
	case models.SchemaImplementationResult:
		return mcp.ImplementationResultArtifactName, `{"summary":"done"}`
	case models.SchemaResearch:
		return mcp.ResearchArtifactName, `{"summary":"researched","findings":[{"id":"r1","title":"f"}]}`
	case models.SchemaTestResult:
		return mcp.TestResultArtifactName, `{"summary":"tested","passed":1,"failed":0,"skipped":0}`
	case models.SchemaReview:
		return mcp.ReviewArtifactName, `{"summary":"reviewed","verdict":"approve"}`
	case models.SchemaMergeRequest:
		return mcp.MergeRequestArtifactName, `{"summary":"delivered","items":[{"repo":"app","sourceBranch":"feature/impl","targetBranch":"main","url":"https://example.com/app/pull/1","provider":"github","state":"created"}]}`
	}
	return "", ""
}

const fakePageHTML = "<!doctype html><html><head><style>body{color:red}</style></head><body><h1>demo</h1></body></html>"

// writeDeclaredProducts writes every product an auto Agent declares.
func (f *fakeProvider) writeDeclaredProducts(req runtime.NodeReq) error {
	if req.Caps == nil {
		return nil
	}
	f.mu.Lock()
	skipStructured, skipPage := f.structuredSkipProduces, f.visualSkipProduces
	f.structuredVisits++
	if f.skipStructuredAfter > 0 && f.structuredVisits > f.skipStructuredAfter {
		skipStructured = true
	}
	f.mu.Unlock()
	for _, w := range req.Caps.Writes {
		if w.Schema == models.SchemaPage {
			if skipPage {
				continue
			}
			body := fakePageHTML
			if custom, ok := f.visualBodyByNode[req.NodeID]; ok && custom != "" {
				body = custom
			}
			if _, err := f.host.WriteArtifact(req.RunID, req.Token, req.NodeID, mcp.PageArtifactName, body, "html"); err != nil {
				return err
			}
			continue
		}
		name, body := fakeStructured(w.Schema)
		if name == "" || skipStructured {
			continue
		}
		body = f.nextStructuredBody(req.NodeID, body)
		if _, err := f.host.WriteArtifact(req.RunID, req.Token, req.NodeID, name, body, "json"); err != nil {
			return err
		}
	}
	return nil
}

// ReactOpen parks the clarify session without chatting (the first LLM turn
// is the user's first message), mirroring the real provider.
func (f *fakeProvider) ReactOpen(ctx context.Context, req runtime.NodeReq) runtime.ReactTurn {
	f.mu.Lock()
	setupErr := f.reactSetupErr
	applied := f.reactOpenRouteApplied
	notice := f.reactOpenNotice
	f.mu.Unlock()
	if setupErr != nil {
		return runtime.ReactTurn{
			SetupErr: setupErr,
			Msg:      "(沙箱启动失败,无法开始澄清:" + setupErr.Error() + ")",
			Events:   []models.AcpEvent{{Kind: "message", Text: "react open failed: " + setupErr.Error()}},
		}
	}
	f.recordChatRoute("open", req)
	return runtime.ReactTurn{RouteApplied: applied, ModelNotice: notice}
}

type chatRouteSnap struct {
	Kind            string
	NodeID          string
	Reset           bool
	Set             bool
	ConfigurationID string
	ModelID         string
	Effort          string
}

func (f *fakeProvider) recordChatRoute(kind string, req runtime.NodeReq) {
	snap := chatRouteSnap{Kind: kind, NodeID: req.NodeID, Reset: req.ResetToDefaultModel}
	if req.ChatRoute != nil && req.ChatRoute.Set {
		snap.Set = true
		snap.ConfigurationID = req.ChatRoute.ConfigurationID
		snap.ModelID = req.ChatRoute.ModelID
		snap.Effort = req.ChatRoute.ReasoningEffort
	}
	f.mu.Lock()
	f.chatRoutes = append(f.chatRoutes, snap)
	f.mu.Unlock()
}

func (f *fakeProvider) chatRouteSnaps() []chatRouteSnap {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]chatRouteSnap(nil), f.chatRoutes...)
}

// ReactResume records the carried dialogue, then opens like ReactOpen.
func (f *fakeProvider) ReactResume(ctx context.Context, req runtime.NodeReq, history []models.ReactMessage) runtime.ReactTurn {
	f.mu.Lock()
	if f.resumed == nil {
		f.resumed = map[string][]models.ReactMessage{}
	}
	f.resumed[req.NodeID] = append([]models.ReactMessage(nil), history...)
	f.mu.Unlock()
	return f.ReactOpen(ctx, req)
}

// ReactReply concludes the clarification with no further questions (or on a
// forced finish), writing the declared produces artifact like the real provider
// harvests one.
func (f *fakeProvider) ReactReply(ctx context.Context, req runtime.NodeReq, history []models.ReactMessage, human string, images []models.PromptImage, force bool) runtime.ReactTurn {
	f.recordChatRoute("reply", req)
	t := f.reactReply(ctx, req, history, human, images, force)
	f.mu.Lock()
	if t.Usage == nil {
		t.Usage = models.CloneTokenUsage(f.reactUsage)
	}
	f.mu.Unlock()
	return t
}

func (f *fakeProvider) reactReply(ctx context.Context, req runtime.NodeReq, history []models.ReactMessage, human string, images []models.PromptImage, force bool) runtime.ReactTurn {
	f.mu.Lock()
	if f.reactReplyCalls == nil {
		f.reactReplyCalls = map[string]int{}
	}
	f.reactReplyCalls[req.NodeID]++
	f.reactHumans = append(f.reactHumans, human)
	pending := f.reactPending
	if pending > 0 && !force {
		f.reactPending--
	}
	skip := f.reactSkipProduces
	stayOpen := f.reactForceStayOpen
	interrupted := f.reactInterrupted
	chatErr := f.reactChatErr
	hold := f.reactHold
	tools := append([]models.AcpEvent(nil), f.reactTools...)
	f.mu.Unlock()
	if interrupted {
		return runtime.ReactTurn{Msg: "半截旁白", Done: false, Interrupted: true,
			Events: []models.AcpEvent{{Kind: "message", Text: "idle-timeout"}}}
	}
	if force && chatErr != nil {
		return runtime.ReactTurn{
			Msg:    "(澄清回复失败:" + chatErr.Error() + ")",
			Done:   true,
			Err:    chatErr,
			Events: []models.AcpEvent{{Kind: "message", Text: "react reply chat failed: " + chatErr.Error()}},
		}
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return runtime.ReactTurn{Msg: "(已中断)", Done: false, Err: ctx.Err(),
				Events: []models.AcpEvent{{Kind: "message", Text: "clarify-cancelled"}}}
		}
	}
	if !force {
		f.mu.Lock()
		var scripted *runtime.ReactTurn
		if len(f.reactScript) > 0 {
			s := f.reactScript[0]
			f.reactScript = f.reactScript[1:]
			scripted = &s
		}
		f.mu.Unlock()
		if scripted != nil {
			return *scripted
		}
	}
	if stayOpen {
		if f.recordCalls {
			f.emitAsk(req)
		} else {
			f.host.SetPendingQuestions(req.RunID, req.NodeID, []models.ReactQuestion{{ID: "q-open", Prompt: "仍有待拍板问题。"}})
		}
		qs := f.host.TakePendingQuestions(req.RunID, req.NodeID)
		return runtime.ReactTurn{Msg: "仍有待拍板问题。", Questions: qs, Done: false,
			Events: []models.AcpEvent{{Kind: "message", Text: "force-stay-open"}}}
	}
	// Still gathering info: keep the dialogue open with another question.
	if pending > 0 && !force {
		if f.recordCalls {
			f.emitAsk(req)
		} else {
			f.host.SetPendingQuestions(req.RunID, req.NodeID, []models.ReactQuestion{{ID: "q2", Prompt: "还需要一点信息。"}})
		}
		qs := f.host.TakePendingQuestions(req.RunID, req.NodeID)
		return runtime.ReactTurn{Msg: "请继续补充。", Questions: qs, Done: false,
			Events: append(tools, models.AcpEvent{Kind: "message", Text: "follow-up"})}
	}
	content := "## 结论\n\n" + human
	if skip {
		if !force {
			f.host.ClearOutcome(req.RunID, req.NodeID)
			return runtime.ReactTurn{Msg: "完成(缺产物)。", Done: false,
				Result: runtime.NodeResult{OutputMd: content, Outputs: map[string]any{}}}
		}
		// Confirm without writing the products -> contract miss.
		f.host.SetOutcomeAllowed(req.RunID, true)
		f.emitOutcome(req, nil)
		return runtime.ReactTurn{Msg: "完成(缺产物)。", Done: true,
			Result: runtime.NodeResult{OutputMd: content, Outputs: map[string]any{}}}
	}
	out := map[string]any{"clarified_requirement": content}
	if msg, err := f.writeClarifyProducts(req, human); err != nil {
		return runtime.ReactTurn{Msg: msg + err.Error() + ")。", Done: true,
			Result: runtime.NodeResult{OutputMd: content, Outputs: out}}
	}
	if !force {
		// Mirror the real provider: the dialogue only ends on confirm.
		f.host.ClearOutcome(req.RunID, req.NodeID)
		f.host.SetOutcomeAllowed(req.RunID, false)
		return runtime.ReactTurn{Msg: "信息已充分。", Done: false, Result: runtime.NodeResult{OutputMd: content, Outputs: out}}
	}
	f.host.SetOutcomeAllowed(req.RunID, true)
	f.emitOutcome(req, nil)
	return runtime.ReactTurn{Msg: "信息已充分。", Done: true,
		Result: runtime.NodeResult{OutputMd: content, Outputs: out}}
}

// writeClarifyProducts writes a clarify Agent's products: the requirement
// (from the human's words) and plan unless skipped, optional ones on request.
func (f *fakeProvider) writeClarifyProducts(req runtime.NodeReq, human string) (string, error) {
	f.mu.Lock()
	skipPlan, writeOpt := f.clarifySkipPlan, f.clarifyWriteOptional
	f.mu.Unlock()
	if req.Caps.WritesSchema(models.SchemaClarifiedRequirement) {
		body := fmt.Sprintf(`{
		"title":"需求","summary":%q,"background":"测试背景",
		"goals":["完成需求"],"in_scope":["本功能"],"out_of_scope":["其它"],
		"functional_requirements":[{"id":"f1","title":"需求","detail":"实现所述需求","priority":"must","acceptance_criteria":["可验收"]}],
		"assumptions":["无额外假设(已与用户确认)"],"dependencies":["无额外依赖(已与用户确认)"],"constraints":["无额外约束(已与用户确认)"]
	}`, human)
		if _, err := f.host.WriteArtifact(req.RunID, req.Token, req.NodeID, mcp.ClarifiedRequirementArtifactName, body, "json"); err != nil {
			return "完成(写产物失败:", err
		}
	}
	for _, w := range req.Caps.Writes {
		if w.Schema == models.SchemaClarifiedRequirement || (w.Schema == models.SchemaPlan && skipPlan) || (!w.Required && !writeOpt) {
			continue
		}
		name, body := fakeStructured(w.Schema)
		if name == "" {
			continue
		}
		if _, err := f.host.WriteArtifact(req.RunID, req.Token, req.NodeID, name, body, "json"); err != nil {
			return "完成(写产物失败:", err
		}
	}
	return "", nil
}

// --- runtime.ReviewProvider (post-run ReAct review phase) --------------------
// The fake keeps a parked "session" per node id (a bool) so HasLiveSession is
// meaningful. ReviseInPlace re-writes the node's reserved structured product
// (like the agent rewriting it via set_*) and stays non-Done, mirroring the
// real provider's keep-editing turn.

func (f *fakeProvider) parkKey(runID, nodeID string) string { return runID + "|" + nodeID }

func (f *fakeProvider) ReviseInPlace(ctx context.Context, req runtime.NodeReq, history []models.ReactMessage, human string, images []models.PromptImage) runtime.ReactTurn {
	f.host.NoteNodeChange(req.RunID, req.NodeID)
	if strings.HasPrefix(human, prompts.Text(req.Language, prompts.ContractReviewConfirmFinalize, nil)) {
		return f.confirmFinalize(req)
	}
	f.mu.Lock()
	skipWrite := f.reviseSkipWrite
	revErr := f.reviseErr
	hold := f.reviseHold
	if f.reviseCalls == nil {
		f.reviseCalls = map[string]int{}
	}
	f.reviseCalls[req.NodeID]++
	hook := f.reviseHook
	f.mu.Unlock()
	if hook != nil {
		hook(req, human)
	}

	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return runtime.ReactTurn{Msg: "(已中断)", Done: false, Err: ctx.Err(),
				Events: []models.AcpEvent{{Kind: "message", Text: "revise-cancelled"}}}
		}
	}

	if !skipWrite && req.Caps != nil {
		for _, w := range req.Caps.Writes {
			if w.Schema == models.SchemaPage {
				if !f.visualSkipProduces {
					body := f.nextStructuredBody(req.NodeID,
						"<!doctype html><html><body><h1>revised</h1></body></html>")
					_, _ = f.host.WriteArtifact(req.RunID, req.Token, req.NodeID, mcp.PageArtifactName, body, "html")
				}
				continue
			}
			if name, body := fakeStructured(w.Schema); name != "" {
				body = f.nextStructuredBody(req.NodeID, body)
				_, _ = f.host.WriteArtifact(req.RunID, req.Token, req.NodeID, name, body, "json")
			}
		}
	}
	msg := "已按标注就地修改。"
	if revErr != nil {
		msg = "就地修改失败: " + revErr.Error()
	}
	f.mu.Lock()
	usage := models.CloneTokenUsage(f.reviseUsage)
	f.mu.Unlock()
	return runtime.ReactTurn{Msg: msg, Done: false, Err: revErr, Usage: usage,
		Events: []models.AcpEvent{{Kind: "message", Text: "revise-in-place"}}}
}

// confirmFinalize mirrors the review confirm finalize turn: the agent keeps
// its products and ends the node with node_complete (handoff included).
func (f *fakeProvider) confirmFinalize(req runtime.NodeReq) runtime.ReactTurn {
	f.mu.Lock()
	if f.confirmCalls == nil {
		f.confirmCalls = map[string]int{}
	}
	f.confirmCalls[req.NodeID]++
	msg, skip := f.confirmMsg, f.confirmSkipOutcome
	f.mu.Unlock()
	if !skip {
		f.emitOutcome(req, nil)
	}
	if msg == "" {
		msg = "已按聊天记录核对产物。"
	}
	return runtime.ReactTurn{Msg: msg, Events: []models.AcpEvent{{Kind: "message", Text: "confirm-finalize"}}}
}

func (f *fakeProvider) CheckGit(ctx context.Context, req runtime.NodeReq) runtime.ReactTurn {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Mirror the real policy for clarify Agents: only adopted Live edits are
	// committable. Other Agents stand in for a dirty committing workspace.
	if req.Caps.Clarify() && !req.LiveEdits {
		return runtime.ReactTurn{}
	}
	if f.retired[f.parkKey(req.RunID, req.NodeID)] {
		f.wrapUpAfterRetire = true
	}
	if req.Caps.ReviewEnabled() && f.confirmCalls[req.NodeID] == 0 {
		f.wrapUpBeforeConfirm = true
	}
	if f.wrapUpCalls == nil {
		f.wrapUpCalls = map[string]int{}
	}
	f.wrapUpCalls[req.NodeID]++
	return runtime.ReactTurn{Msg: f.wrapUpMsg}
}

func (f *fakeProvider) EnsureHandoff(ctx context.Context, req runtime.NodeReq) runtime.ReactTurn {
	f.mu.Lock()
	if f.handoffChecks == nil {
		f.handoffChecks = map[string]int{}
	}
	f.handoffChecks[req.NodeID]++
	if f.host.OutcomeCurrent(req.RunID, req.NodeID) {
		f.mu.Unlock()
		return runtime.ReactTurn{}
	}
	if f.handoffPrompts == nil {
		f.handoffPrompts = map[string]int{}
	}
	f.handoffPrompts[req.NodeID]++
	msg, emit := f.handoffCheckMsg, f.handoffCheckOutcome
	f.mu.Unlock()
	if emit {
		f.emitOutcome(req, nil)
	}
	return runtime.ReactTurn{Msg: msg}
}

func (f *fakeProvider) HasLiveSession(runID, nodeID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retired[f.parkKey(runID, nodeID)] {
		return false
	}
	return true // the fake always has a "parked" session until retired
}

func (f *fakeProvider) RetireSession(runID, nodeID string) {
	f.mu.Lock()
	if f.retired == nil {
		f.retired = map[string]bool{}
	}
	f.retired[f.parkKey(runID, nodeID)] = true
	f.mu.Unlock()
}

// CancelSessionTurn is a no-op for the fake (no live ACP); optional interface.
func (f *fakeProvider) CancelSessionTurn(runID, nodeID string) {}

func (f *fakeProvider) SessionBridgeState(runID, nodeID string) (runtime.BridgeStatus, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sandboxBridgeClient != nil {
		return runtime.ClientBridgeStatus(f.sandboxBridgeClient)
	}
	if !f.sandboxBusy && !f.sandboxDesynced {
		return runtime.BridgeStatus{}, false
	}
	return runtime.BridgeStatus{
		Known: true, Busy: f.sandboxBusy, Desynced: f.sandboxDesynced,
		RunningOpID: f.sandboxRunningOp, LastDoneOpID: f.sandboxLastDone,
		Waiting: f.sandboxWaiting,
	}, true
}

func (f *fakeProvider) AbortSessionTurn(runID, nodeID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.abortCalls++
	if !f.abortOK {
		return false
	}
	f.sandboxBusy = false
	f.sandboxDesynced = false
	f.sandboxRunningOp = ""
	f.sandboxLastDone = ""
	f.sandboxWaiting = 0
	return true
}

func (f *fakeProvider) LiveMarkerSIDs(_ context.Context, _, _ string) ([]string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.liveNotParked {
		return nil, false, nil
	}
	return append([]string(nil), f.liveMarkers...), true, f.liveScanErr
}

func (f *fakeProvider) InstallLiveGuard(_ context.Context, _, _ string, _ lang.Tag) {
	f.mu.Lock()
	f.liveGuardCalls++
	f.mu.Unlock()
}

func (f *fakeProvider) setLiveMarkers(sids ...string) {
	f.mu.Lock()
	f.liveMarkers = sids
	f.mu.Unlock()
}
