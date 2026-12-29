// Package streamjson implements the Anthropic-style "stream-json" NDJSON codec
// (as emitted by `claude -p --output-format stream-json`). Each stdout line is a
// JSON object describing an init / assistant / user / result event. The codec
// is transport-agnostic and driven by the oneshot engine.
package streamjson

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"backend/internal/envutil"
	"backend/internal/provider"
	"backend/internal/provider/oneshot"
)

// PromptMode selects how the user turn is delivered to the CLI: some
// stream-json CLIs take the prompt as the value of the print flag (argv),
// others read a stream-json user message envelope from stdin.
type PromptMode int

const (
	// PromptArg passes the prompt as the value of the print flag: `-p <prompt>`.
	PromptArg PromptMode = iota
	// PromptStdinJSON keeps `-p` standalone, adds `--input-format stream-json`,
	// and feeds a `{"type":"user","message":{...}}` envelope on stdin. stdin
	// stays open for the turn: further envelopes steer it, and
	// `--replay-user-messages` acknowledges each one as it is consumed.
	PromptStdinJSON
)

// Config parameterizes a stream-json CLI so the same parser serves several
// Anthropic-compatible agents.
type Config struct {
	AgentName  provider.Name
	Bin        string   // executable, e.g. "claude"
	Runtime    string   // capabilities label
	ConfigRoot string   // default config tree
	BaseArgs   []string // fixed args after --output-format, e.g. ["--verbose"]
	// PromptMode selects prompt delivery (default PromptArg).
	PromptMode PromptMode
	// WorkspaceFlag, when set, pins the workspace: `<flag> <cwd>`.
	WorkspaceFlag string
	// ResumeFlag is the flag used to resume a prior session (e.g. "--resume").
	ResumeFlag string
	// ModelFlag is the flag used to pin a model (e.g. "--model"); empty => omit.
	ModelFlag string
	// PermissionFlag/PermissionValue applied when AutoPermission is set
	// (e.g. "--permission-mode" / "acceptEdits").
	PermissionFlag  string
	PermissionValue string
	// AuthEnvFn normalizes credentials (nil => passthrough).
	AuthEnvFn func(env []string) []string
	Catalog   []provider.Model
}

// New builds a one-shot provider for a stream-json CLI.
func New(c Config) provider.Provider { return oneshot.NewProvider(&codec{c: c}) }

type codec struct{ c Config }

// NewTurnParser keeps result fallback state local to one subprocess. Registry
// codecs are shared by sessions, so they must never retain a turn's text state.
func (d *codec) NewTurnParser(provider.OpenOptions) oneshot.LineParser {
	if d.c.AgentName == provider.Gemini {
		return d
	}
	return &turnParser{codec: d, tasks: d.newTasks()}
}

type turnParser struct {
	codec   *codec
	tasks   *claudeTasks
	hasText bool
}

func (p *turnParser) ParseLine(line []byte) oneshot.ParseResult {
	result := p.codec.parseLine(line, p.tasks)
	for _, message := range result.Msgs {
		if message.Kind == oneshot.KindText && strings.TrimSpace(message.Text) != "" {
			p.hasText = true
		}
	}
	if !p.hasText && result.StopReason == "end_turn" {
		var terminal streamEvent
		if json.Unmarshal(line, &terminal) == nil && terminal.Type == "result" && terminal.Subtype == "success" &&
			!terminal.IsError && terminal.StopReason != "refusal" && strings.TrimSpace(terminal.Result) != "" {
			// CodeBuddy may report its complete answer only in result.result.
			// Keep it when the assistant stream was absent, without duplicating
			// the answer normal streams already delivered.
			result.Msgs = append(result.Msgs, oneshot.Msg{Kind: oneshot.KindText, Text: terminal.Result})
			p.hasText = true
		}
	}
	return result
}

func (d *codec) AgentName() provider.Name { return d.c.AgentName }
func (d *codec) Bin() string              { return d.c.Bin }
func (d *codec) Runtime() string          { return d.c.Runtime }
func (d *codec) ConfigRoot() string       { return d.c.ConfigRoot }
func (d *codec) ReportsUsage() bool       { return true }
func (d *codec) PromptViaStdin() bool     { return d.c.PromptMode != PromptArg }

// SupportsImages reports whether this codec can carry image attachments.
// Only PromptStdinJSON (Claude-family --input-format stream-json) can embed
// Anthropic image content blocks; argv / raw-stdin modes cannot.
func (d *codec) SupportsImages() bool { return d.c.PromptMode == PromptStdinJSON }

// TurnInput reports whether the CLI takes steering envelopes mid-turn.
func (d *codec) TurnInput() bool { return d.c.PromptMode == PromptStdinJSON }

// StdinBytes is the payload written to stdin when PromptViaStdin is true. For
// PromptStdinJSON it is a stream-json user message (optionally with images);
// otherwise the raw prompt (images must already have been rejected by oneshot).
func (d *codec) StdinBytes(prompt string, images []provider.PromptImage) []byte {
	if d.c.PromptMode == PromptStdinJSON {
		return userEnvelope(prompt, images)
	}
	return []byte(prompt)
}

func (d *codec) AuthEnv(env []string) []string {
	if d.c.AuthEnvFn != nil {
		env = d.c.AuthEnvFn(env)
	}
	return env
}

func (d *codec) Models(context.Context) ([]provider.Model, error) { return d.c.Catalog, nil }

func (d *codec) Args(opts provider.OpenOptions, prompt, resumeID string) []string {
	args := []string{d.c.Bin, "-p"}
	if d.c.PromptMode == PromptArg {
		args = append(args, prompt)
	}
	args = append(args, "--output-format", "stream-json")
	if d.c.PromptMode == PromptStdinJSON {
		args = append(args, "--input-format", "stream-json", "--replay-user-messages")
	}
	args = append(args, d.c.BaseArgs...)
	// --strict-mcp-config means "only MCP from --mcp-config". Without a path,
	// Claude/CodeBuddy load zero servers without this path. CONFIG_ROOT wins
	// over the image's default CLI home.
	configRoot := strings.TrimSpace(os.Getenv("CONFIG_ROOT"))
	if configRoot == "" {
		configRoot = d.c.ConfigRoot
	}
	args = appendStrictMcpConfigPath(args, configRoot, opts.CustomArgs)
	if d.c.WorkspaceFlag != "" && opts.Cwd != "" {
		args = append(args, d.c.WorkspaceFlag, opts.Cwd)
	}
	if d.c.ModelFlag != "" && opts.Model != "" && opts.Model != "auto" {
		args = append(args, d.c.ModelFlag, opts.Model)
	}
	if d.c.ResumeFlag != "" && resumeID != "" {
		args = append(args, d.c.ResumeFlag, resumeID)
	}
	if opts.AutoPermission && d.c.PermissionFlag != "" {
		args = append(args, d.c.PermissionFlag, d.c.PermissionValue)
	}
	args = append(args, opts.CustomArgs...)
	return args
}

// appendStrictMcpConfigPath adds `--mcp-config <ConfigRoot>/mcp.json` when
// BaseArgs enabled --strict-mcp-config but neither BaseArgs nor CustomArgs
// already supply --mcp-config.
func appendStrictMcpConfigPath(args []string, configRoot string, custom []string) []string {
	if !containsFlag(args, "--strict-mcp-config") {
		return args
	}
	if containsFlag(args, "--mcp-config") || containsFlag(custom, "--mcp-config") {
		return args
	}
	configRoot = strings.TrimSpace(configRoot)
	if configRoot == "" {
		return args
	}
	return append(args, "--mcp-config", filepath.Join(configRoot, "mcp.json"))
}

func containsFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

// userEnvelope builds the single-line stream-json user message an
// `--input-format stream-json` CLI expects on stdin. Images use Anthropic
// content-block shape (source.base64) so Claude / CodeBuddy can consume them.
func userEnvelope(prompt string, images []provider.PromptImage) []byte {
	content := make([]any, 0, 1+len(images))
	if prompt != "" || len(images) == 0 {
		content = append(content, map[string]any{"type": "text", "text": prompt})
	}
	for _, img := range images {
		mime := strings.TrimSpace(img.MimeType)
		if mime == "" {
			mime = "image/png"
		}
		content = append(content, map[string]any{
			"type": "image",
			"source": map[string]any{
				"type":       "base64",
				"media_type": mime,
				"data":       img.Data,
			},
		})
	}
	payload := map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": content,
		},
	}
	data, err := json.Marshal(payload)
	if err != nil {
		log.Printf("streamjson: marshal user envelope failed: %v", err)
		return []byte(prompt)
	}
	return append(data, '\n')
}

// --- wire shapes (Anthropic stream-json) -----------------------------------

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
	// Thinking carries reasoning text in the dialect that puts it in a
	// dedicated field (e.g. `{"type":"thinking","thinking":"..."}`) rather than
	// reusing `text`.
	Thinking string          `json:"thinking"`
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
	// ToolUseID correlates a tool_result back to its tool_use; the block uses
	// `tool_use_id`, not `id`.
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

// thinkingText returns the reasoning text regardless of which field carries it.
func (b contentBlock) thinkingText() string {
	if b.Thinking != "" {
		return b.Thinking
	}
	return b.Text
}

// resultID returns the tool-call id a tool_result refers to.
func (b contentBlock) resultID() string {
	if b.ToolUseID != "" {
		return b.ToolUseID
	}
	return b.ID
}

type message struct {
	ID         string         `json:"id"`
	Model      string         `json:"model"`
	Content    []contentBlock `json:"content"`
	StopReason string         `json:"stop_reason"`
	Usage      *wireUsage     `json:"usage"`
}

// wireUsage accepts both the Anthropic snake_case spelling
// (input_tokens / cache_read_input_tokens / cache_creation_input_tokens) and
// the camelCase variant some CLIs emit (inputTokens / cacheReadTokens /
// cacheWriteTokens), so one parser serves several stream-json dialects.
//
// Claude Code ≥2026 result.usage also carries nested objects (server_tool_use,
// cache_creation) and strings (service_tier). Those must be ignored — a rigid
// map[string]int64 would fail the whole result line and drop token totals.
type wireUsage struct {
	InputTokens         int64
	OutputTokens        int64
	CacheReadTokens     int64
	CacheCreationTokens int64
	TotalTokens         int64
	reported            bool
}

func (u *wireUsage) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	// A malformed usage object must not discard the enclosing result.
	if b[0] != '{' {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	pick := func(keys ...string) int64 {
		for _, k := range keys {
			v, ok := raw[k]
			if !ok {
				continue
			}
			var n int64
			if json.Unmarshal(v, &n) == nil {
				u.reported = true
				return n
			}
		}
		return 0
	}
	u.InputTokens = pick("input_tokens", "inputTokens")
	u.OutputTokens = pick("output_tokens", "outputTokens")
	u.CacheReadTokens = pick("cache_read_input_tokens", "cacheReadTokens", "cache_read_tokens", "cacheReadInputTokens")
	u.CacheCreationTokens = pick("cache_creation_input_tokens", "cacheWriteTokens", "cache_creation_tokens", "cacheCreationInputTokens")
	reported := u.reported
	u.TotalTokens = pick("total_tokens", "totalTokens")
	u.reported = reported
	return nil
}

type streamEvent struct {
	AITitle         string               `json:"aiTitle"`
	ParentToolUseID string               `json:"parent_tool_use_id"`
	AgentID         string               `json:"agent_id"`
	ToolUseResult   json.RawMessage      `json:"tool_use_result"`
	Type            string               `json:"type"`
	Subtype         string               `json:"subtype"`
	SessionID       string               `json:"session_id"`
	Model           string               `json:"model"`
	Text            string               `json:"text"` // top-level text (e.g. thinking deltas)
	Message         *message             `json:"message"`
	Usage           *wireUsage           `json:"usage"`
	ModelUsage      map[string]wireUsage `json:"modelUsage"`
	Result          string               `json:"result"`
	IsError         bool                 `json:"is_error"`
	NumTurns        *int                 `json:"num_turns"`
	StopReason      string               `json:"stop_reason"`
	// IsReplay marks a stdin user message echoed by --replay-user-messages.
	IsReplay bool `json:"isReplay"`
}

func (d *codec) ParseLine(line []byte) oneshot.ParseResult {
	return d.parseLine(line, d.newTasks())
}

func (d *codec) parseLine(line []byte, tasks *claudeTasks) oneshot.ParseResult {
	if d.c.AgentName == provider.Gemini {
		return parseGeminiLine(line)
	}
	var ev streamEvent
	if err := json.Unmarshal(line, &ev); err != nil {
		log.Printf("streamjson: skip invalid event: %v", err)
		return oneshot.ParseResult{}
	}
	// A forwarded frame has no authority over the parent session, usage,
	// steering receipts, or terminal state, even when its call is unknown.
	if ev.Type == "ai-title" {
		if ev.ParentToolUseID != "" || ev.AgentID != "" || ev.AITitle == "" {
			return oneshot.ParseResult{}
		}
		return oneshot.ParseResult{SessionID: ev.SessionID, SessionTitle: ev.AITitle}
	}
	if ev.ParentToolUseID != "" {
		return tasks.childFrame(ev.ParentToolUseID, ev)
	}
	if tasks != nil && ev.Type == "system" && strings.HasPrefix(ev.Subtype, "task_") {
		return tasks.systemFrame(line)
	}
	var res oneshot.ParseResult
	res.SessionID = ev.SessionID
	res.TracksSessionUsage = d.c.AgentName == provider.CodeBuddy
	res.TracksModelUsage = d.c.AgentName == provider.ClaudeCode

	switch ev.Type {
	case "thinking":
		// Some CLIs stream reasoning as top-level events with subtype
		// delta/completed rather than as assistant content blocks.
		if ev.Text != "" {
			res.Msgs = append(res.Msgs, oneshot.Msg{Kind: oneshot.KindThinking, Text: ev.Text})
		}
	case "assistant":
		d.parseAssistant(&res, ev, tasks)
	case "user":
		parseUser(&res, ev, tasks)
	case "result":
		d.parseResult(&res, ev)
	}
	return res
}

func addUsage(res *oneshot.ParseResult, u *wireUsage, model string, inclusiveInput bool) {
	if u == nil || !u.reported {
		return
	}
	if model == "" {
		model = "default"
	}
	if res.Usage == nil {
		res.Usage = map[string]provider.TokenUsage{}
	}
	res.Usage[model] = provider.TokenUsage{
		InputTokens:      u.InputTokens,
		OutputTokens:     u.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens,
		CacheWriteTokens: u.CacheCreationTokens,
	}
	// CodeBuddy's assistant/flat counters include cached input; its
	// modelUsage counters are already disjoint. Qwen exposes inclusive
	// input via total_tokens == input_tokens + output_tokens.
	if inclusiveInput || u.TotalTokens > 0 && u.TotalTokens == u.InputTokens+u.OutputTokens {
		value := res.Usage[model]
		value.InputTokens = max(value.InputTokens-value.CacheReadTokens-value.CacheWriteTokens, 0)
		res.Usage[model] = value
	}
}

func (d *codec) parseAssistant(res *oneshot.ParseResult, ev streamEvent, tasks *claudeTasks) {
	if ev.Message == nil {
		return
	}
	for _, b := range ev.Message.Content {
		switch b.Type {
		case "text":
			if b.Text != "" {
				res.Msgs = append(res.Msgs, oneshot.Msg{Kind: oneshot.KindText, Text: b.Text})
			}
		case "thinking", "redacted_thinking":
			if t := b.thinkingText(); t != "" {
				res.Msgs = append(res.Msgs, oneshot.Msg{Kind: oneshot.KindThinking, Text: t})
			}
		case "tool_use":
			if tasks != nil && tasks.start(res, b) {
				continue
			}
			res.Msgs = append(res.Msgs, oneshot.Msg{
				Kind: oneshot.KindToolUse, ToolCallID: b.ID, ToolTitle: b.Name, RawInput: b.Input,
			})
		}
	}
	addUsage(res, ev.Message.Usage, ev.Message.Model, d.c.AgentName == provider.CodeBuddy)
	res.UsagePartial = len(res.Usage) > 0
	// Claude Code emits one assistant event per content block, each
	// repeating the whole message's usage.
	res.UsageMessageID = ev.Message.ID
}

func parseUser(res *oneshot.ParseResult, ev streamEvent, tasks *claudeTasks) {
	if ev.IsReplay {
		res.UserMessagesConsumed = 1
		return
	}
	if ev.Message == nil {
		return
	}
	for _, b := range ev.Message.Content {
		if b.Type == "tool_result" {
			if tasks != nil && tasks.result(res, b, ev) {
				continue
			}
			res.Msgs = append(res.Msgs, oneshot.Msg{
				Kind: oneshot.KindToolResult, ToolCallID: b.resultID(), Text: extractText(b.Content),
			})
		}
	}
}

func (d *codec) parseResult(res *oneshot.ParseResult, ev streamEvent) {
	if d.c.AgentName == provider.CodeBuddy && ev.Usage != nil && ev.Usage.reported {
		res.SessionUsage = &provider.TokenUsage{
			InputTokens:      max(ev.Usage.InputTokens-ev.Usage.CacheReadTokens-ev.Usage.CacheCreationTokens, 0),
			OutputTokens:     ev.Usage.OutputTokens,
			CacheReadTokens:  ev.Usage.CacheReadTokens,
			CacheWriteTokens: ev.Usage.CacheCreationTokens,
		}
	}
	// Claude Code reports per-model totals. Other stream-json adapters
	// can report a single aggregate usage object.
	if len(ev.ModelUsage) > 0 {
		for model, u := range ev.ModelUsage {
			uu := u
			addUsage(res, &uu, model, false)
		}
		// Claude Code's modelUsage runs over the whole session: --resume
		// restores the counters of the last completed turn.
		res.UsageIsSessionTotal = res.TracksModelUsage
	} else if !res.TracksSessionUsage {
		addUsage(res, ev.Usage, ev.Model, d.c.AgentName == provider.CodeBuddy)
	}
	// Native result totals already include the preceding assistant samples.
	// Preserve those samples only when the terminal event reports no total.
	res.UsageIsTotal = len(res.Usage) > 0
	if ev.IsError || strings.HasPrefix(ev.Subtype, "error") {
		res.StopReason = "failed"
		if ev.NumTurns != nil && *ev.NumTurns == 0 {
			// A failure before any turn ran (Claude Code rejecting --resume
			// of a missing conversation) echoes the requested session id;
			// it is not evidence that the session exists.
			res.SessionID = ""
		}
		if ev.Result != "" {
			res.Msgs = append(res.Msgs, oneshot.Msg{Kind: oneshot.KindError, Text: ev.Result})
		}
	} else if ev.StopReason == "refusal" || ev.Subtype == "refusal" {
		res.StopReason = "refusal"
		text := ev.Result
		if text == "" {
			text = "Agent refused the request"
		}
		res.Msgs = append(res.Msgs, oneshot.Msg{Kind: oneshot.KindError, Text: text})
	} else {
		res.StopReason = "end_turn"
	}
}

// extractText flattens a tool_result content payload (string or block array).
func extractText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []contentBlock
	if json.Unmarshal(raw, &blocks) == nil {
		var out string
		for _, b := range blocks {
			out += b.Text
		}
		return out
	}
	return ""
}

// ClaudeAuthEnv normalizes the Anthropic key aliases. It also caps how long
// claude -p waits on background shells after its last turn (10m by default,
// then it kills them) at SANDBOX_BG_TASK_GRACE, the oneshot background grace;
// an explicit CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS wins.
func ClaudeAuthEnv(env []string) []string {
	env = envutil.SetIfEmpty(env, provider.ClaudeCodePlatformEnv,
		envutil.FirstNonEmpty(provider.ClaudeCodeAuthKeys()...))
	return envutil.SetIfEmpty(env, "CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS",
		strconv.FormatInt(oneshot.BackgroundGrace().Milliseconds(), 10))
}

func truncateForLog(b []byte, n int) string {
	s := string(b)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
