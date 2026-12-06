package modelrouting

// Wire values shared with the named enums in models.
const (
	BackendCursor          = "cursor"
	BackendClaudeCode      = "claude_code"
	BackendCodeBuddy       = "codebuddy"
	BackendTrae            = "trae"
	BackendOpenCode        = "opencode"
	BackendCodex           = "codex"
	BackendDeepSeekHarness = "deepseek_harness"
	BackendKimiCode        = "kimi_code"
	BindingPlatform        = "platform"
	BindingConnection      = "connection"
	BindingConfiguration   = "configuration"
	RoutingActive          = "active"
	RoutingDisabled        = "disabled"
	AuthBearer             = "bearer"
	AuthAPIKey             = "x-api-key"
)

// autoModelID asks the coding tool to select its own default model.
const autoModelID = "auto"
