package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"backend/internal/acp"
	"backend/internal/i18n"
	"backend/internal/provider"
)

const clientName = "grasp"

// rpcTimeout bounds request/response calls that do not wait for a turn.
var rpcTimeout = 30 * time.Second

// rpcInvalidRequest is the JSON-RPC code the app-server answers, among other
// refusals, for a thread it does not know.
const rpcInvalidRequest = -32600

// session is one app-server process and its thread.
type session struct {
	conn    *acp.Conn
	opts    provider.OpenOptions
	env     []string
	onEvent func(json.RawMessage)
	cleanup func()

	cwd, fsRoot string
	// model is the display model: the connection's chat model, else what the
	// thread reported.
	model       string
	threadID    string
	forkedFrom  string
	nativeTools bool

	// turnMu serializes Prompt; one turn runs on the thread at a time.
	turnMu sync.Mutex

	mu            sync.Mutex
	turn          *activeTurn
	cumUsage      map[string]provider.TokenUsage
	ledger        *provider.UsageLedger[threadUsage]
	pendingTitles provider.PendingTitles
	// subagents are the threads this thread spawned that may still run.
	subagents map[string]bool

	closeOnce sync.Once
}

// activeTurn is the running turn as seen through notifications.
type activeTurn struct {
	platform           provider.PlatformCall
	bound              chan struct{}
	compact, compacted bool
	id                 string
	done               chan turnEnd
	// Non-nil until the turn/start reply identifies this turn and
	// notifications received before the reply have been drained.
	pending []notification
	// streamed holds items whose text arrived as deltas; their completed
	// item is not emitted again.
	streamed map[string]bool
	usage    turnUsage
	errText  string
	// Child callbacks finish before prompt_done. They never hold session.mu.
	childrenMu     sync.Mutex
	childrenClosed bool
	children       map[string]childRun
	childUsage     map[turnRef]turnUsage
	childThreads   map[string]childThread
	activities     map[childActivity]bool
	collabs        map[string]map[string]string
}

type turnEnd struct {
	status  string
	errText string
}

func newSession(conn *acp.Conn, opts provider.OpenOptions, env []string, onEvent func(json.RawMessage), cleanup func()) *session {
	fsRoot := opts.FSRoot
	if fsRoot == "" {
		fsRoot = opts.Cwd
	}
	s := &session{conn: conn, opts: opts, env: env, onEvent: onEvent, cleanup: cleanup, cwd: opts.Cwd, fsRoot: fsRoot,
		cumUsage: map[string]provider.TokenUsage{}, subagents: map[string]bool{}}
	conn.SetNotificationHandler(s.onNotification)
	conn.SetRequestHandler(s.onRequest)
	go func() { <-conn.Done(); s.release() }()
	return s
}

func (s *session) handshake(ctx context.Context, opts provider.OpenOptions) error {
	init, err := s.conn.Call(ctx, "initialize", map[string]any{
		"clientInfo":   map[string]any{"name": clientName, "title": "Grasp", "version": "1"},
		"capabilities": map[string]any{"experimentalApi": true},
	})
	if err != nil {
		return fmt.Errorf("codex initialize: %w", err)
	}
	if err := s.conn.Notify("initialized", nil); err != nil {
		return fmt.Errorf("codex initialized: %w", err)
	}
	modern := supportsDynamicTools(init)
	supported := modern && s.supportsPlatform(ctx)
	params := map[string]any{"cwd": s.cwd, "approvalPolicy": "never", "sandbox": sandboxMode(opts.AutoPermission)}
	if s.model == "" && opts.Model != "" && opts.Model != "auto" {
		params["model"] = opts.Model
	}
	if opts.ResumeSessionID != "" {
		resume := maps.Clone(params)
		resume["threadId"] = opts.ResumeSessionID
		// openThread only reads the thread ID and model. Returning every turn
		// in one JSON-RPC line can exceed the ACP reader's size limit.
		resume["excludeTurns"] = true
		s.applyProcessSettings(ctx, resume)
		err := s.resumePlatformThread(ctx, resume, modern, supported)
		if !missingThread(err, opts.ResumeSessionID) {
			return err
		}
		// The thread is gone (e.g. its rollout did not survive a cold restore);
		// any other failure is reported rather than losing the conversation.
		// A fresh thread reports a new SessionID, which tells the bridge.
		log.Printf("codex: thread/resume %s was refused, using a new thread: %v", opts.ResumeSessionID, err)
	}
	// Codex usage analytics group threads by source; an unset one counts as unknown.
	params["threadSource"] = "user"
	return s.openPlatformThread(ctx, "thread/start", params, supported)
}

// thread/read and thread/resume report a missing rollout differently.
// An invalid request while importing a fork must never reset a conversation.
func missingThread(err error, id string) bool {
	var rpcErr *acp.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.Code != rpcInvalidRequest {
		return false
	}
	switch rpcErr.Message {
	case "no rollout found for thread id " + id, "thread not loaded: " + id, "thread not found: " + id:
		return true
	}
	return false
}

// applyProcessSettings makes a resumed thread run with this process's
// settings. thread/resume keeps the model, reasoning effort and service tier
// recorded in the thread: naming the model re-derives model and effort from
// the -c overrides, and the tier must be passed itself.
func (s *session) applyProcessSettings(ctx context.Context, resume map[string]any) {
	var res struct {
		Config struct {
			Model       string `json:"model"`
			ServiceTier string `json:"service_tier"`
		} `json:"config"`
	}
	if raw, err := s.conn.Call(ctx, "config/read", map[string]any{}); err == nil {
		_ = json.Unmarshal(raw, &res)
	}
	if res.Config.ServiceTier != "" {
		resume["serviceTier"] = res.Config.ServiceTier
	}
	if _, named := resume["model"]; named {
		return
	}
	model := res.Config.Model
	if model == "" {
		model = s.defaultModel(ctx)
	}
	if model != "" {
		resume["model"] = model
	}
}

// defaultModel is the catalog's default model, or empty.
func (s *session) defaultModel(ctx context.Context) string {
	raw, err := s.conn.Call(ctx, "model/list", map[string]any{})
	if err != nil {
		log.Printf("codex: cannot determine the current model; the resumed thread keeps its settings: %v", err)
		return ""
	}
	var res struct {
		Data []struct {
			ID        string `json:"id"`
			IsDefault bool   `json:"isDefault"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &res)
	for _, m := range res.Data {
		if m.IsDefault {
			return m.ID
		}
	}
	return ""
}

func (s *session) openThread(ctx context.Context, method string, params map[string]any) error {
	raw, err := s.conn.Call(ctx, method, params)
	if err != nil {
		return fmt.Errorf("codex %s: %w", method, err)
	}
	var res struct {
		Thread struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"thread"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Thread.ID == "" {
		return fmt.Errorf("codex %s: no thread in response", method)
	}
	s.mu.Lock()
	s.threadID = res.Thread.ID
	s.pendingTitles.Add(res.Thread.Name)
	s.mu.Unlock()
	s.conn.SetLogSID(s.threadID)
	if s.model == "" {
		s.model = res.Model
	}
	return nil
}

// sandboxMode never asks for approval; it decides what commands may touch.
func sandboxMode(auto bool) string {
	if auto {
		return "danger-full-access"
	}
	return "workspace-write"
}

func (s *session) SessionID() string { return s.threadID }
func (s *session) CWD() string       { return s.cwd }
func (s *session) FSRoot() string    { return s.fsRoot }

func (s *session) Info() provider.AgentInfo {
	return provider.AgentInfo{Name: string(provider.Codex), Title: string(provider.Codex), ModelID: s.model, ModelName: s.model}
}

func (s *session) ReportsUsage() bool { return true }

func (s *session) CumulativeUsage() map[string]provider.TokenUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return provider.CopyUsage(s.cumUsage)
}

// AgentPIDs is the app-server; the commands it runs are its descendants.
func (s *session) AgentPIDs() []int {
	if pid := s.conn.PID(); pid > 0 {
		return []int{pid}
	}
	return nil
}

// Capabilities: turn/steer joins the running turn; thread/resume reopens the
// thread in a new app-server.
func (s *session) Capabilities() provider.Capabilities {
	return provider.Capabilities{Steer: true, Resume: true, Compact: true, TurnScopedTools: s.nativeTools}
}

// Steer appends input to the running turn (turn/steer).
func (s *session) Steer(text string) error {
	s.mu.Lock()
	t := s.turn
	var id string
	if t != nil && !t.compact {
		id = t.id
	}
	s.mu.Unlock()
	if id == "" {
		return provider.ErrNoActiveTurn
	}
	clientID := "grasp-steer-" + strconv.FormatUint(steerSeq.Add(1), 10)
	ctx, cancel := context.WithTimeout(context.Background(), steerTimeout)
	defer cancel()
	_, err := s.conn.Call(ctx, "turn/steer", map[string]any{
		"threadId": s.threadID, "expectedTurnId": id, "input": textInput(text), "clientUserMessageId": clientID,
	})
	if errors.Is(err, context.DeadlineExceeded) {
		return s.steerLanded(t, clientID)
	}
	if err != nil && !s.turnActive(t) {
		return provider.ErrNoActiveTurn
	}
	return err
}

// steerTimeout bounds the turn/steer call; steerCheckTimeout the read that
// settles an unanswered one. Together they stay within provider.SteerTimeout
// plus the margin the platform allows. Vars so tests can shrink them.
var (
	steerTimeout      = provider.SteerTimeout
	steerCheckTimeout = 5 * time.Second
)

var steerSeq atomic.Uint64

// steerLanded settles a turn/steer that got no answer by whether the turn
// recorded its input, so input that reached the turn is never run again as
// the next one. A turn that ended without it never took it: Codex does not
// end a turn while steered input is pending.
func (s *session) steerLanded(t *activeTurn, clientID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), steerCheckTimeout)
	defer cancel()
	raw, err := s.conn.Call(ctx, "thread/turns/list", map[string]any{"threadId": s.threadID, "limit": 1, "itemsView": "full"})
	if err != nil {
		return fmt.Errorf(i18n.F(i18n.SteerUnconfirmed), err)
	}
	var page struct {
		Data []struct {
			ID    string `json:"id"`
			Items []struct {
				Type     string `json:"type"`
				ClientID string `json:"clientId"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return fmt.Errorf(i18n.F(i18n.SteerUnconfirmed), err)
	}
	for _, turn := range page.Data {
		for _, item := range turn.Items {
			if turn.ID == t.id && item.Type == "userMessage" && item.ClientID == clientID {
				return nil
			}
		}
	}
	if s.turnActive(t) {
		return errors.New(i18n.T(i18n.CodexSteerNoReply))
	}
	return provider.ErrNoActiveTurn
}

func (s *session) turnActive(t *activeTurn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turn == t
}

// Cancel interrupts the running turn. Prompt waits for its turn/completed.
func (s *session) Cancel() error {
	s.mu.Lock()
	var id string
	if s.turn != nil {
		id = s.turn.id
	}
	s.mu.Unlock()
	if id != "" {
		go s.interrupt(context.Background(), s.threadID, id)
	}
	return nil
}

func (s *session) interrupt(ctx context.Context, threadID, turnID string) {
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	if _, err := s.conn.Call(ctx, "turn/interrupt", map[string]any{"threadId": threadID, "turnId": turnID}); err != nil {
		log.Printf("codex: turn/interrupt %s: %v", turnID, err)
	}
}

func (s *session) Close() error {
	err := s.conn.Close()
	s.release()
	return err
}

func (s *session) release() {
	s.closeOnce.Do(func() {
		if s.cleanup != nil {
			s.cleanup()
		}
	})
}

func (s *session) Done() <-chan struct{} { return s.conn.Done() }

// ConfigFiles: the app-server reads its login and config once at start.
func (s *session) ConfigFiles() []string {
	home := s.configHome()
	return []string{filepath.Join(home, "auth.json"), filepath.Join(home, "config.toml")}
}

func (s *session) configHome() string {
	home := configRoot
	for _, kv := range s.env {
		if v, ok := strings.CutPrefix(kv, "CODEX_HOME="); ok && v != "" {
			home = v
		}
	}
	return home
}

// ExitInfo reaps the app-server and composes the operator-facing banner.
func (s *session) ExitInfo() (string, error) {
	waitErr := s.conn.Wait()
	var sb strings.Builder
	sb.WriteString(i18n.T(i18n.CodexExited))
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			fmt.Fprintf(&sb, i18n.T(i18n.ExitCodeSuffix), ee.ExitCode())
		} else {
			fmt.Fprintf(&sb, " %v。", waitErr)
		}
	}
	if re := s.conn.ReadErr(); re != nil {
		fmt.Fprintf(&sb, " stdout: %v。", re)
	}
	return sb.String(), waitErr
}

// Prompt runs one turn and blocks until turn/completed. A cancelled ctx
// interrupts the turn instead of stopping the process.
func (s *session) Prompt(ctx context.Context, text string, images []provider.PromptImage) (provider.TurnResult, error) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	text, err := provider.WithAttachments(text, images)
	if err != nil {
		return s.finishFailed(ctx, err)
	}
	t := &activeTurn{done: make(chan turnEnd, 1), streamed: map[string]bool{}, pending: []notification{}}
	s.mu.Lock()
	if s.nativeTools {
		t.platform = provider.PromptTools(ctx)
		t.bound = make(chan struct{})
	}
	s.turn = t
	titles := s.pendingTitles.Take()
	s.mu.Unlock()
	for _, title := range titles {
		s.emitUpdate(provider.TitleUpdate(title))
	}
	defer func() {
		s.mu.Lock()
		if t.bound != nil && t.id == "" {
			close(t.bound)
		}
		if s.turn == t {
			s.turn = nil
		}
		s.mu.Unlock()
	}()

	// Not bound to ctx: once sent, the app-server may already run the turn,
	// so a cancel must wait for its id, interrupt it and wait for the end.
	startCtx, cancelStart := context.WithTimeout(context.Background(), rpcTimeout)
	raw, err := s.conn.Call(startCtx, "turn/start", map[string]any{"threadId": s.threadID, "input": textInput(text)})
	cancelStart()
	if errors.Is(err, context.DeadlineExceeded) {
		// Unanswered: the turn may be running. Stopping the app-server is
		// the only way to be sure it is not; the bridge revives the thread.
		log.Printf("codex: turn/start did not answer within %s, ending app-server", rpcTimeout)
		_ = s.conn.Close()
	}
	if err != nil {
		return s.finishFailed(ctx, err)
	}
	var started struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if json.Unmarshal(raw, &started) != nil || started.Turn.ID == "" {
		// A turn may be running, but without its id we cannot interrupt it.
		_ = s.conn.Close()
		log.Printf("codex: no turn id in turn/start response, ending app-server")
		return s.finishFailed(ctx, errors.New(i18n.T(i18n.CodexTurnFailed)))
	}
	s.bindTurn(t, started.Turn.ID)

	var end turnEnd
	select {
	case end = <-t.done:
		if end.status != "completed" {
			// A turn that failed or was interrupted leaves no subagent behind.
			s.haltSubagents()
		} else if err := s.awaitSubagents(ctx, t); errors.Is(err, provider.ErrSubagentHostExited) {
			end = turnEnd{status: "failed", errText: "codex app-server exited while subagents were running"}
		} else if err != nil {
			end = turnEnd{status: "interrupted"}
		}
	case <-ctx.Done():
		grace := time.After(provider.InterruptGrace)
		go s.interrupt(context.Background(), s.threadID, t.id)
		select {
		case end = <-t.done:
		case <-grace:
			log.Printf("codex: turn %s did not answer the interrupt within %s, ending app-server", t.id, provider.InterruptGrace)
			_ = s.conn.Close()
			end = turnEnd{status: "interrupted"}
		case <-s.conn.Done():
			end = turnEnd{status: "interrupted"}
		}
		s.haltSubagents()
	case <-s.conn.Done():
		end = turnEnd{status: "failed", errText: "codex app-server exited during the turn"}
		if ctx.Err() != nil {
			end.status = "interrupted"
		}
	}
	return s.finishTurn(ctx, t, end)
}

// awaitSubagents holds a completed turn until every subagent the thread
// spawned has stopped. A subagent whose state is unknown counts as running.
func (s *session) awaitSubagents(ctx context.Context, t *activeTurn) error {
	return provider.AwaitSubagents(ctx, provider.SubagentWait{
		CallID:   "subagents-" + t.id,
		Running:  func(ctx context.Context) (int, error) { return len(s.runningSubagents(ctx)), nil },
		Halt:     s.haltSubagents,
		HostDone: s.conn.Done(),
		Emit:     s.emitUpdate,
	})
}

// haltSubagents interrupts every tracked subagent still running and returns
// once none is. Interrupts repeat on each poll, so a lost request is retried;
// subagents that do not stop within InterruptGrace take the app-server down,
// and the bridge revives the thread like a crash.
func (s *session) haltSubagents() {
	ctx, cancel := context.WithTimeout(context.Background(), provider.InterruptGrace)
	defer cancel()
	for {
		running := s.runningSubagents(ctx)
		if len(running) == 0 {
			return
		}
		for _, id := range running {
			if turn := s.activeTurnOf(ctx, id); turn != "" {
				s.interrupt(ctx, id, turn)
			}
		}
		select {
		case <-s.conn.Done():
			return
		case <-ctx.Done():
			log.Printf("codex: sub-Agents %v did not stop within %s, ending app-server", running, provider.InterruptGrace)
			_ = s.conn.Close()
			return
		case <-time.After(provider.HaltPoll):
		}
	}
}

// activeTurnOf is the id of the thread's turn in progress, or "".
func (s *session) activeTurnOf(ctx context.Context, threadID string) string {
	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	raw, err := s.conn.Call(ctx, "thread/turns/list", map[string]any{"threadId": threadID, "limit": 1, "itemsView": "notLoaded"})
	if err != nil {
		log.Printf("codex: reading the turns of sub-Agent %s failed: %v", threadID, err)
		return ""
	}
	var page struct {
		Data []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &page) != nil || len(page.Data) == 0 || page.Data[0].Status != "inProgress" {
		return ""
	}
	return page.Data[0].ID
}

// runningSubagents asks the app-server which tracked subagents are still
// active and forgets the others. A thread the app-server reports as not
// found is not waited for; one whose state is unknown (no answer, an internal
// error) still is, until the turn's own deadline.
func (s *session) runningSubagents(ctx context.Context) []string {
	s.mu.Lock()
	ids := slices.Sorted(maps.Keys(s.subagents))
	s.mu.Unlock()
	var running []string
	for _, id := range ids {
		active, err := s.threadActive(ctx, id)
		var refused *acp.RPCError
		switch {
		case errors.As(err, &refused) && refused.Code == rpcInvalidRequest:
			log.Printf("codex: sub-Agent %s cannot be read, no longer waiting: %v", id, err)
		case err != nil:
			log.Printf("codex: sub-Agent %s state unknown, still waiting: %v", id, err)
			active = true
		}
		if active {
			running = append(running, id)
			continue
		}
		s.mu.Lock()
		delete(s.subagents, id)
		s.mu.Unlock()
	}
	return running
}

func (s *session) threadActive(ctx context.Context, threadID string) (bool, error) {
	rctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	raw, err := s.conn.Call(rctx, "thread/read", map[string]any{"threadId": threadID})
	if err != nil {
		return false, err
	}
	var out struct {
		Thread struct {
			childThread
			Status struct {
				Type string `json:"type"`
			} `json:"status"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return false, err
	}
	if out.Thread.ID == threadID {
		s.noteChildThread(out.Thread.childThread)
	}
	return out.Thread.Status.Type == "active", nil
}

// finishTurn settles usage and stop reason, emits prompt_done and returns the
// error contract the bridge expects for each cancel cause.
func (s *session) finishTurn(ctx context.Context, t *activeTurn, end turnEnd) (provider.TurnResult, error) {
	s.finishChildren(ctx, t, end.status == "completed")
	// Late notifications for this turn may still be applied under s.mu.
	s.mu.Lock()
	samples, errText := t.usage, t.errText
	s.mu.Unlock()
	usage, uncertain := s.settleUsage(samples)
	partial := uncertain || end.status != "completed"
	s.mu.Lock()
	provider.AddUsage(s.cumUsage, usage)
	s.mu.Unlock()
	res := provider.TurnResult{Usage: usage, UsagePartial: partial}
	switch end.status {
	case "completed":
		res.StopReason = "end_turn"
		s.emitPromptDone(res.StopReason, usage, partial)
		return res, nil
	case "interrupted":
		return provider.EndInterrupted(ctx, s.emit, s.threadID, usage)
	default:
		res.StopReason = "failed"
		msg := s.diagnostic(firstNonEmpty(end.errText, errText, i18n.T(i18n.CodexTurnFailed)))
		s.emitError(msg)
		s.emitPromptDone(res.StopReason, usage, partial)
		return res, errors.New(msg)
	}
}

func (s *session) finishFailed(ctx context.Context, err error) (provider.TurnResult, error) {
	return provider.EndFailed(ctx, s.emit, s.threadID, s.diagnostic(err.Error()))
}

// onRequest answers server requests. Approval policy "never" means the
// app-server does not ask for approvals; anything it does ask is declined so
// a turn can never block on a prompt no one will answer.
func (s *session) onRequest(_ context.Context, method string, id json.RawMessage, raw json.RawMessage) error {
	if method == "item/tool/call" {
		return s.conn.RespondRaw(id, s.invokePlatform(raw))
	}
	log.Printf("codex: refusing app-server request %s (unattended session)", method)
	switch method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		return s.conn.RespondRaw(id, map[string]any{"decision": "decline"})
	case "execCommandApproval", "applyPatchApproval":
		return s.conn.RespondRaw(id, map[string]any{"decision": "denied"})
	case "mcpServer/elicitation/request":
		return s.conn.RespondRaw(id, map[string]any{"action": "decline"})
	default:
		return s.conn.RespondError(id, -32601, "not supported by this client: "+method)
	}
}

// diagnostic is the user-facing form of a Codex error: auth failures get
// actionable text, credentials are hidden.
func (s *session) diagnostic(text string) string {
	return provider.RedactDiagnostic(rewriteCodexAuthError(text), s.env)
}

func textInput(text string) []any {
	return []any{map[string]any{"type": "text", "text": text}}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
