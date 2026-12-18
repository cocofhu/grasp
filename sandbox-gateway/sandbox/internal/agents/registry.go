// Package agents is the single source of truth for the active agent provider.
//
// It resolves the provider selected by AGENT_PROVIDER and exposes the stable
// facade used by the handler/service
// layers (FromEnv / Current / Get / ConfigRoot / RuntimeLabel). Concrete
// providers live under internal/provider/* and are transport-specific
// (long-lived ACP, one-shot stream-json / NDJSON / plain-text, ...). Adding a
// new agent means registering one entry here — the WSP wire protocol is
// unaffected.
package agents

import (
	"log"
	"os"
	"strings"

	"backend/internal/envutil"
	"backend/internal/provider"
	"backend/internal/provider/acpx"
	"backend/internal/provider/codex"
	"backend/internal/provider/copilot"
	"backend/internal/provider/cursorsdk"
	"backend/internal/provider/deepseek"
	"backend/internal/provider/kimicode"
	"backend/internal/provider/openclaw"
	"backend/internal/provider/opencode"
	"backend/internal/provider/opencodejson"
	"backend/internal/provider/pi"
	"backend/internal/provider/streamjson"
)

// Name re-exports provider.Name for callers.
type Name = provider.Name

// registry maps each agent name to its provider (one singleton per agent).
//
// Default transport per agent tracks each CLI's primary headless contract:
//   - @cursor/sdk (long-lived Node bridge, JSON lines over stdio): cursor.
//   - stream-json (one-shot, spawn per turn + --resume): claude_code /
//     codebuddy / gemini. Fresh subprocess each turn; multi-turn continuity via
//     a resume pointer. These are the primary transports.
//   - run --format json (one-shot NDJSON): deveco.
//   - json event lines (one-shot): copilot / openclaw.
//   - app-server (long-lived, JSON-RPC over stdio): codex.
//   - serve (long-lived, HTTP + event stream): opencode.
//   - rpc (long-lived, JSON lines over stdio): pi.
//   - ACP (long-lived, JSON-RPC over stdio): kimi / hermes / kiro / qoder /
//     grok / trae / antigravity — these CLIs are ACP-native, so a persistent process is the
//     right fit.
var registry = map[Name]provider.Provider{
	// --- @cursor/sdk (long-lived Node bridge) --------------------------------
	// Loads project and user settings (~/.cursor rules and mcp.json), not
	// plugins or team policy; the session's MCP servers are passed inline.
	provider.Cursor: cursorsdk.New(cursorsdk.Config{
		Runtime:    provider.CursorRuntime,
		ConfigRoot: provider.CursorConfigRoot,
		AuthEnvFn:  firstAuthEnv(provider.CursorPlatformEnv, provider.CursorAuthKeys()),
	}),
	// --- stream-json family (one-shot; primary) ----------------------------
	// claude: `-p --output-format stream-json --input-format stream-json`,
	// prompt fed as a stream-json user envelope on stdin. Autonomous headless
	// run => bypass permissions; the interactive question tool is disabled.
	// --strict-mcp-config + streamjson auto --mcp-config: headless -p does not
	// load ConfigRoot/mcp.json by default (verified claude 2.1.241); without this
	// pair grasp-tool from SANDBOX_INJECT never reaches the tool list.
	provider.ClaudeCode: streamjson.New(streamjson.Config{
		AgentName:  provider.ClaudeCode,
		Bin:        provider.ClaudeCodeBinary,
		Runtime:    provider.ClaudeCodeRuntime,
		ConfigRoot: provider.ClaudeCodeConfigRoot,
		PromptMode: streamjson.PromptStdinJSON,
		BaseArgs:   []string{"--verbose", "--strict-mcp-config", "--permission-mode", "bypassPermissions", "--disallowedTools", "AskUserQuestion"},
		ResumeFlag: "--resume",
		ModelFlag:  "--model",
		AuthEnvFn:  streamjson.ClaudeAuthEnv,
	}),
	// codebuddy: Claude-compatible stream-json fork. --strict-mcp-config
	// isolates MCP to --mcp-config only (ignores user/project mcp.json).
	// streamjson.Args auto-adds --mcp-config <ConfigRoot>/mcp.json so the
	// Approving-seeded grasp-tool is not wiped to "zero MCP servers".
	provider.CodeBuddy: streamjson.New(streamjson.Config{
		AgentName:  provider.CodeBuddy,
		Bin:        provider.CodeBuddyBinary,
		Runtime:    provider.CodeBuddyRuntime,
		ConfigRoot: provider.CodeBuddyConfigRoot,
		PromptMode: streamjson.PromptStdinJSON,
		BaseArgs:   []string{"--verbose", "--strict-mcp-config", "--permission-mode", "bypassPermissions", "--disallowedTools", "AskUserQuestion"},
		ResumeFlag: "--resume",
		ModelFlag:  "--model",
		AuthEnvFn:  firstAuthEnv(provider.CodeBuddyPlatformEnv, provider.CodeBuddyAuthKeys()),
	}),
	// gemini: `-p <prompt> --output-format stream-json`, prompt in argv, `-r`
	// resume. Tracks the Gemini-family stream-json event schema.
	provider.Gemini: streamjson.New(streamjson.Config{
		AgentName:  provider.Gemini,
		Bin:        "gemini",
		Runtime:    "gemini-stream-json",
		ConfigRoot: "/root/.gemini",
		PromptMode: streamjson.PromptArg,
		ResumeFlag: "-r",
		ModelFlag:  "-m",
		AuthEnvFn:  genericAuthEnv("GEMINI_API_KEY", "ACP_GEMINI_API_KEY", "GOOGLE_API_KEY"),
	}),

	// --- run --format json family (one-shot NDJSON) ------------------------
	// deveco: `run --format json --dangerously-skip-permissions <prompt>`,
	// resume via `--session <id>`.
	provider.DevEco: opencodejson.New(opencodejson.Config{
		AgentName:     provider.DevEco,
		Bin:           "deveco",
		Runtime:       "deveco-json",
		ConfigRoot:    "/root/.deveco",
		BaseArgs:      []string{"run", "--format", "json", "--dangerously-skip-permissions"},
		WorkspaceFlag: "--dir",
		ResumeFlag:    "--session",
		ModelFlag:     "--model",
		AuthEnvFn:     genericAuthEnv("DEVECO_API_KEY", "ACP_DEVECO_API_KEY"),
	}),

	// --- app-server (long-lived) ------------------------------------------
	// codex: `codex app-server`; one thread per session, turns steered with
	// turn/steer and stopped with turn/interrupt.
	provider.Codex: codex.New(),
	// opencode: `opencode serve`; prompts and steering over HTTP, the
	// transcript from its event stream, abort without stopping the server.
	provider.OpenCode: opencode.New(opencode.Config{AuthEnvFn: openCodeAuthEnv}),

	// --- other one-shot CLIs (dedicated codecs) ----------------------------
	// copilot: `-p <prompt> --output-format json --allow-all --no-ask-user`,
	// resume via `--resume <id>`. JSONL envelope { type: "dotted.name", data }
	// with a synthetic "result" line; parsed by the dedicated copilot codec.
	provider.Copilot: copilot.New(copilot.Config{
		AgentName:  provider.Copilot,
		Bin:        "copilot",
		Runtime:    "copilot-json",
		ConfigRoot: "/root/.copilot",
		AuthEnvFn:  genericAuthEnv("GITHUB_TOKEN", "ACP_COPILOT_API_KEY", "COPILOT_API_KEY"),
	}),
	// pi: `pi --mode rpc --session <file>`; steering and abort over the RPC
	// commands, the session file is the resume pointer.
	provider.Pi: pi.New(pi.Config{
		Bin:        "pi",
		Runtime:    "pi-rpc",
		ConfigRoot: "/root/.pi",
		AuthEnvFn:  genericAuthEnv("ANTHROPIC_API_KEY", "ACP_PI_API_KEY", "PI_API_KEY"),
	}),
	// openclaw: `openclaw agent --local --json --session-id <id> --message
	// <prompt>`. Emits a single pretty-printed JSON result document (payloads +
	// meta); parsed whole-buffer by the dedicated openclaw codec.
	provider.OpenClaw: openclaw.New(openclaw.Config{
		AgentName:  provider.OpenClaw,
		Bin:        "openclaw",
		Runtime:    "openclaw-json",
		ConfigRoot: "/root/.openclaw",
		AuthEnvFn:  genericAuthEnv("OPENCLAW_API_KEY", "ACP_OPENCLAW_API_KEY"),
	}),

	// --- ACP family (long-lived, JSON-RPC over stdio) ----------------------
	provider.DeepSeekHarness: deepseek.New(),
	provider.KimiCode:        kimicode.New(),
	provider.Trae:            traeProvider(),
	provider.Hermes:          acpSpec(provider.Hermes, "hermes-acp", "/root/.hermes", "hermes", []string{"acp"}, "HERMES_API_KEY"),
	provider.Kiro:            acpSpec(provider.Kiro, "kiro-acp", "/root/.kiro", "kiro-cli", []string{"acp", "--trust-all-tools"}, "KIRO_API_KEY"),
	provider.Qoder:           acpSpec(provider.Qoder, "qoder-acp", "/root/.qoder", "qodercli", []string{"--yolo", "--acp"}, "QODER_PERSONAL_ACCESS_TOKEN"),
	provider.Grok:            grokProvider(),
	provider.Antigravity:     antigravityProvider(),
}

// acpSpec builds a long-lived ACP provider for a CLI without a bespoke backend
// package. Model selection for ACP CLIs is negotiated in-session (session/new /
// session/set_model), so the model is not appended to argv here.
func acpSpec(name provider.Name, runtime, configRoot, bin string, args []string, apiKeyVar string) provider.Provider {
	return acpx.New(acpx.Spec{
		AgentName:  name,
		Runtime:    runtime,
		ConfigRoot: configRoot,
		Bin:        bin,
		ArgsFn: func(string) []string {
			return append([]string(nil), args...)
		},
		AuthEnvFn: genericAuthEnv(apiKeyVar, "ACP_"+strings.ToUpper(string(name))+"_API_KEY"),
	})
}

// grok: `grok agent stdio`. The session/prompt result's _meta.usage carries
// the turn's per-model counters (verified grok 1.0.92).
func grokProvider() provider.Provider {
	return acpx.New(acpx.Spec{
		AgentName:  provider.Grok,
		Runtime:    "grok-acp",
		ConfigRoot: "/root/.grok",
		Bin:        "grok",
		ArgsFn: func(string) []string {
			return []string{"--no-auto-update", "agent", "--always-approve", "stdio"}
		},
		AuthEnvFn:   genericAuthEnv("XAI_API_KEY", "ACP_GROK_API_KEY"),
		ResultUsage: true,
	})
}

// antigravity: `agy acp`. It refuses session/new until authenticate names a
// method; a Gemini key selects gemini-api-key, otherwise the stored Google
// login. Model and thought level are session config options. Model API
// failures arrive as reply text on an end_turn result (verified agy 1.5.14).
func antigravityProvider() provider.Provider {
	return acpx.New(acpx.Spec{
		AgentName:  provider.Antigravity,
		Runtime:    "antigravity-acp",
		ConfigRoot: "/root/.antigravity",
		Bin:        "agy",
		ArgsFn:     func(string) []string { return []string{"acp"} },
		AuthEnvFn:  genericAuthEnv("GEMINI_API_KEY", "ANTIGRAVITY_API_KEY", "GOOGLE_API_KEY"),
		AuthMethodFn: func(env []string) string {
			if envutil.Get(env, "GEMINI_API_KEY") != "" {
				return "gemini-api-key"
			}
			return "oauth-personal"
		},
		ResultUsage: true,
		ConfigModel: true,
		FailureText: func(text string) bool {
			return strings.HasPrefix(strings.TrimSpace(text), "⚠ agent executor error:")
		},
	})
}

// genericAuthEnv normalizes the first non-empty alias into nativeVar.
func genericAuthEnv(nativeVar string, aliases ...string) func(env []string) []string {
	return firstAuthEnv(nativeVar, append([]string{nativeVar}, aliases...))
}

func firstAuthEnv(nativeVar string, keys []string) func(env []string) []string {
	return func(env []string) []string {
		return envutil.SetIfEmpty(env, nativeVar, envutil.FirstNonEmpty(keys...))
	}
}

func openCodeAuthEnv(env []string) []string {
	keys := provider.OpenCodeAuthKeys()
	if envutil.Get(env, "GRASP_OPENCODE_PROVIDER") != "opencode" {
		return firstAuthEnv(provider.OpenCodePlatformEnv, keys)(env)
	}
	// Preserve the selected value so the official adapter can reject malformed
	// authorization before any config writes; trimming here would hide CR/LF.
	for _, key := range keys {
		if value := envutil.Get(env, key); value != "" {
			return envutil.Upsert(env, provider.OpenCodePlatformEnv, value)
		}
	}
	return env
}

// FromEnv resolves the active provider name from AGENT_PROVIDER, defaulting to
// cursor. Unknown values are logged and ignored (cursor is used).
func FromEnv() Name {
	if v := strings.TrimSpace(os.Getenv("AGENT_PROVIDER")); v != "" {
		if _, ok := registry[Name(v)]; ok {
			return Name(v)
		}
		log.Printf("agents: unknown AGENT_PROVIDER=%q, falling back to cursor", v)
	}
	return provider.Cursor
}

// Get returns the provider for name (falls back to cursor).
func Get(n Name) provider.Provider {
	if p, ok := registry[n]; ok {
		return p
	}
	log.Printf("agents: unknown provider=%q, falling back to cursor", n)
	return registry[provider.Cursor]
}

// Current returns the provider selected by the environment.
func Current() provider.Provider { return Get(FromEnv()) }

// ConfigRoot returns the config tree root for capabilities discovery
// (CONFIG_ROOT overrides the active provider's default).
func ConfigRoot() string {
	if r := strings.TrimSpace(os.Getenv("CONFIG_ROOT")); r != "" {
		return r
	}
	return Current().DefaultConfigRoot()
}

// RuntimeLabel is capabilities.agent.runtime for the given provider.
func RuntimeLabel(n Name) string { return Get(n).Runtime() }

// Lookup resolves an explicit managed chat provider. Unknown identities must
// fail before the runtime creates a process or installs any configuration.
func Lookup(n Name) (provider.Provider, bool) {
	p, ok := registry[n]
	return p, ok
}
