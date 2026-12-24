// Package openclaw parses the JSON result document emitted by
// openclaw agent --local --json.
package openclaw

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"backend/internal/provider"
	"backend/internal/provider/oneshot"
)

var sessionCounter uint64

// randomToken returns a process-unique token for seeding a session id.
func randomToken() string {
	return strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatUint(atomic.AddUint64(&sessionCounter, 1), 36)
}

// Config parameterizes the OpenClaw codec.
type Config struct {
	AgentName  provider.Name
	Bin        string
	Runtime    string
	ConfigRoot string
	AuthEnvFn  func(env []string) []string
	Catalog    []provider.Model
}

// New builds a one-shot provider for the OpenClaw CLI.
func New(c Config) provider.Provider {
	return oneshot.NewProvider(&codec{CLI: oneshot.NewCLI(oneshot.CLIConfig{
		AgentName: c.AgentName, Bin: c.Bin, Runtime: c.Runtime, ConfigRoot: c.ConfigRoot,
		AuthEnvFn: c.AuthEnvFn, Catalog: c.Catalog,
	}), c: c})
}

type codec struct {
	oneshot.CLI
	c Config
}

// InitSession allocates a stable session id up front so multi-turn continuity
// survives even when the result document does not echo one back.
func (d *codec) InitSession(provider.OpenOptions) (string, error) {
	return "sbx-" + randomToken(), nil
}

// Args builds `openclaw agent --local --json --session-id <id> [--agent <model>]
// --message <prompt>`. OpenClaw binds the underlying model at agent-registration
// time, so opts.Model is treated as an --agent id, not a --model.
func (d *codec) Args(opts provider.OpenOptions, prompt, resumeID string) []string {
	args := []string{d.c.Bin, "agent", "--local", "--json"}
	if resumeID != "" {
		args = append(args, "--session-id", resumeID)
	}
	if opts.Model != "" && opts.Model != "auto" && !containsFlag(opts.CustomArgs, "--agent") {
		args = append(args, "--agent", opts.Model)
	}
	args = append(args, opts.CustomArgs...)
	args = append(args, "--message", prompt)
	return args
}

// ParseLine satisfies Codec but is unused: the engine drives OpenClaw through
// ParseAll (WholeOutputCodec).
func (d *codec) ParseLine(line []byte) oneshot.ParseResult { return oneshot.ParseResult{} }

// OpenClaw can print a startup log before the JSON document.
func (d *codec) ParseAll(buf []byte) oneshot.ParseResult {
	buf = bytes.TrimSpace(buf)
	for len(buf) > 0 && buf[0] != '{' {
		_, rest, _ := bytes.Cut(buf, []byte("\n"))
		buf = bytes.TrimSpace(rest)
	}
	var doc result
	if json.Unmarshal(buf, &doc) != nil || (doc.Payloads == nil && doc.Meta.DurationMs == 0) {
		return oneshot.ParseResult{
			Msgs:       []oneshot.Msg{{Kind: oneshot.KindError, Text: "openclaw: invalid JSON result"}},
			StopReason: "failed",
		}
	}
	return buildFromResult(doc)
}

func buildFromResult(res result) oneshot.ParseResult {
	var r oneshot.ParseResult
	for _, p := range res.Payloads {
		if p.Text != "" {
			r.Msgs = append(r.Msgs, oneshot.Msg{Kind: oneshot.KindText, Text: p.Text})
		}
	}
	model := "openclaw"
	if res.Meta.AgentMeta != nil {
		if sid, ok := res.Meta.AgentMeta["sessionId"].(string); ok && sid != "" {
			r.SessionID = sid
		}
		if m, ok := res.Meta.AgentMeta["model"].(string); ok && strings.TrimSpace(m) != "" {
			model = strings.TrimSpace(m)
		}
		if u, ok := res.Meta.AgentMeta["usage"].(map[string]any); ok {
			if tu := parseUsage(u); nonZero(tu) {
				r.Usage = map[string]provider.TokenUsage{model: tu}
			}
		}
	}
	return r
}

func parseUsage(data map[string]any) provider.TokenUsage {
	return provider.TokenUsage{
		InputTokens:      int64FirstOf(data, "input", "inputTokens", "input_tokens"),
		OutputTokens:     int64FirstOf(data, "output", "outputTokens", "output_tokens"),
		CacheReadTokens:  int64FirstOf(data, "cacheRead", "cachedInputTokens", "cached_input_tokens", "cache_read", "cache_read_input_tokens"),
		CacheWriteTokens: int64FirstOf(data, "cacheWrite", "cacheCreationInputTokens", "cache_creation_input_tokens", "cache_write"),
	}
}

func int64FirstOf(data map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := data[k]; ok {
			switch n := v.(type) {
			case float64:
				if int64(n) != 0 {
					return int64(n)
				}
			case int64:
				if n != 0 {
					return n
				}
			}
		}
	}
	return 0
}

func nonZero(u provider.TokenUsage) bool {
	return u.InputTokens != 0 || u.OutputTokens != 0 || u.CacheReadTokens != 0 || u.CacheWriteTokens != 0
}

func containsFlag(args []string, flag string) bool {
	prefix := flag + "="
	for _, a := range args {
		if a == flag || strings.HasPrefix(a, prefix) {
			return true
		}
	}
	return false
}

type result struct {
	Payloads []payload `json:"payloads"`
	Meta     meta      `json:"meta"`
}

type payload struct {
	Text string `json:"text"`
}

type meta struct {
	DurationMs int64          `json:"durationMs"`
	AgentMeta  map[string]any `json:"agentMeta"`
}
