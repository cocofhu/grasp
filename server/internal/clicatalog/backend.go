package clicatalog

// Backend identifies the ACP CLI bridge an Agent binds to.
//
//grasp:enum
type Backend string

const (
	BackendUnset           Backend = ""
	BackendCursor          Backend = "cursor"
	BackendClaudeCode      Backend = "claude_code"
	BackendCodeBuddy       Backend = "codebuddy"
	BackendTrae            Backend = "trae"
	BackendOpenCode        Backend = "opencode"
	BackendCodex           Backend = "codex"
	BackendDeepSeekHarness Backend = "deepseek_harness"
	BackendKimiCode        Backend = "kimi_code"
)
